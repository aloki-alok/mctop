//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"syscall/js"
	"time"

	"github.com/aloki-alok/mctop/internal/clients"
	"github.com/aloki-alok/mctop/internal/lint"
	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type scored struct {
	Name     string           `json:"name"`
	Version  string           `json:"version"`
	Protocol string           `json:"protocol"`
	Icons    []sdk.Icon       `json:"icons"`
	Tools    []*sdk.Tool      `json:"tools"`
	Report   lint.Report      `json:"report"`
	Clients  []clients.Result `json:"clients"`
}

type called struct {
	Text    string `json:"text"`
	IsError bool   `json:"isError"`
	Ms      int64  `json:"ms"`
}

var sessions = map[string]*mcpclient.Client{}

func score(ctx context.Context, args []string) (any, error) {
	target := args[0]
	if !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "http://") {
		return nil, errors.New("a web address is needed")
	}
	c, err := mcpclient.Connect(ctx, target, mcpclient.Options{})
	if err != nil {
		return nil, err
	}
	tools, err := c.Tools(ctx)
	if err != nil {
		return nil, err
	}
	sessions[target] = c
	name, version := c.Server()
	return scored{
		Name: name, Version: version, Protocol: c.ProtocolVersion(), Icons: c.Icons(), Tools: tools,
		Report:  lint.Lint(lint.Server{ProtocolVersion: c.ProtocolVersion(), Logging: c.HasLogging(), Tools: tools}),
		Clients: clients.Check(clients.Server{Name: name, Target: target, Instructions: c.Instructions(), Tools: tools}),
	}, nil
}

func call(ctx context.Context, args []string) (any, error) {
	session := sessions[args[0]]
	if session == nil {
		return nil, errors.New("no server is connected")
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(args[2]), &input); err != nil {
		return nil, err
	}
	start := time.Now()
	res, err := session.Call(ctx, args[1], input)
	if err != nil {
		return nil, err
	}
	return called{Text: mcpclient.RenderResult(res), IsError: res.IsError, Ms: time.Since(start).Milliseconds()}, nil
}

func export(name string, run func(context.Context, []string) (any, error)) {
	js.Global().Set(name, js.FuncOf(func(_ js.Value, in []js.Value) any {
		args := make([]string, len(in))
		for i, v := range in {
			args[i] = v.String()
		}
		return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, settle []js.Value) any {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				out, err := run(ctx, args)
				var body []byte
				if err == nil {
					body, err = json.Marshal(out)
				}
				if err != nil {
					settle[1].Invoke(js.Global().Get("Error").New(err.Error()))
					return
				}
				settle[0].Invoke(js.Global().Get("JSON").Call("parse", string(body)))
			}()
			return nil
		}))
	}))
}

func main() {
	export("mctopScore", score)
	export("mctopCall", call)
	select {}
}
