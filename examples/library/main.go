package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/aloki-alok/mctop/mcpclient"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: library <target> <tool> [key=value ...]")
		os.Exit(2)
	}
	target, tool := os.Args[1], os.Args[2]
	args := map[string]any{}
	for _, kv := range os.Args[3:] {
		k, v, _ := strings.Cut(kv, "=")
		var val any
		if json.Unmarshal([]byte(v), &val) != nil {
			val = v
		}
		args[k] = val
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c, err := mcpclient.Connect(ctx, target, mcpclient.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer c.Close()

	tools, err := c.Tools(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, t := range tools {
		fmt.Printf("%s\t%s\n", t.Name, t.Description)
	}

	res, err := c.Call(ctx, tool, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(mcpclient.RenderResult(res))
}
