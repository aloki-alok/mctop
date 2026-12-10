package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/aloki-alok/mctop/internal/gen/openapi"
	"github.com/aloki-alok/mctop/internal/gen/tool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxRespBytes = 1 << 20

type Shape string

const (
	ShapeEndpoint Shape = "endpoint"
	ShapeTask     Shape = "task"
)

type Config struct {
	Shape   Shape
	Doc     *openapi.Document
	Defs    []tool.Def
	BaseURL string
	Headers map[string]string
	Timeout time.Duration
	Version string
}

func New(cfg Config) *sdk.Server {
	name := cfg.Doc.Title
	if name == "" {
		name = "mctop-gen"
	}
	impl := &sdk.Implementation{
		Name:    name,
		Title:   cfg.Doc.Title,
		Version: cfg.Version,
	}
	srv := sdk.NewServer(impl, nil)

	up := upstream{client: &http.Client{Timeout: cfg.Timeout}, base: cfg.BaseURL, headers: cfg.Headers}
	if cfg.Shape == ShapeTask {
		for _, g := range tool.Groups(cfg.Defs) {
			srv.AddTool(&sdk.Tool{
				Name:        g.Name,
				Description: g.Description,
				InputSchema: g.InputSchema,
				Annotations: &sdk.ToolAnnotations{ReadOnlyHint: g.ReadOnly},
			}, up.groupHandler(g))
		}
		return srv
	}
	for _, d := range cfg.Defs {
		srv.AddTool(&sdk.Tool{
			Name:        d.Name,
			Description: d.Description,
			InputSchema: d.InputSchema,
		}, up.handler(d))
	}
	return srv
}

type upstream struct {
	client  *http.Client
	base    string
	headers map[string]string
}

func decodeArgs(req *sdk.CallToolRequest, into any) error {
	if len(req.Params.Arguments) == 0 {
		return nil
	}
	return json.Unmarshal(req.Params.Arguments, into)
}

func (u upstream) handler(d tool.Def) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		args := map[string]any{}
		if err := decodeArgs(req, &args); err != nil {
			return toolError("invalid arguments: " + err.Error()), nil
		}
		return u.call(ctx, d, args), nil
	}
}

func (u upstream) groupHandler(g tool.Group) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		var in struct {
			Action    string         `json:"action"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := decodeArgs(req, &in); err != nil {
			return toolError("invalid arguments: " + err.Error()), nil
		}
		d, ok := g.Actions[in.Action]
		if !ok {
			return toolError(fmt.Sprintf("unknown action %q; pick one of %s", in.Action, strings.Join(slices.Sorted(maps.Keys(g.Actions)), ", "))), nil
		}
		if in.Arguments == nil {
			in.Arguments = map[string]any{}
		}
		return u.call(ctx, d, in.Arguments), nil
	}
}

func (u upstream) call(ctx context.Context, d tool.Def, args map[string]any) *sdk.CallToolResult {
	if required, ok := d.InputSchema["required"].([]string); ok {
		for _, name := range required {
			if _, present := args[name]; !present {
				return toolError(fmt.Sprintf("%s needs %s; required: %s", d.Name, name, strings.Join(required, ", ")))
			}
		}
	}
	hreq, err := tool.BuildRequest(ctx, d, u.base, args)
	if err != nil {
		return toolError(err.Error())
	}
	for k, v := range u.headers {
		hreq.Header.Set(k, v)
	}
	if hreq.Header.Get("Accept") == "" {
		hreq.Header.Set("Accept", "application/json")
	}

	resp, err := u.client.Do(hreq)
	if err != nil {
		return toolError("upstream request failed: " + err.Error())
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRespBytes))
	if err != nil {
		return toolError("read upstream response: " + err.Error())
	}
	return formatResponse(resp, data)
}

func formatResponse(resp *http.Response, data []byte) *sdk.CallToolResult {
	isErr := resp.StatusCode >= 400

	if len(data) == 0 {
		return &sdk.CallToolResult{
			Content: []sdk.Content{&sdk.TextContent{Text: fmt.Sprintf("HTTP %s (no content)", resp.Status)}},
			IsError: isErr,
		}
	}

	pretty, obj := prettyJSON(data)
	text := pretty
	if isErr {
		text = fmt.Sprintf("HTTP %s\n\n%s", resp.Status, pretty)
	}

	res := &sdk.CallToolResult{
		Content: []sdk.Content{&sdk.TextContent{Text: text}},
		IsError: isErr,
	}
	if obj != nil {
		res.StructuredContent = obj
	}
	return res
}

func prettyJSON(body []byte) (string, map[string]any) {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return string(body), nil
	}
	indented, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(body), nil
	}
	obj, _ := v.(map[string]any)
	return string(indented), obj
}

func toolError(msg string) *sdk.CallToolResult {
	return &sdk.CallToolResult{
		Content: []sdk.Content{&sdk.TextContent{Text: msg}},
		IsError: true,
	}
}
