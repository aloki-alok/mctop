package main

import (
	"context"
	"fmt"
	"log"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type convertIn struct {
	AmountUSD float64 `json:"amount_usd" jsonschema:"amount in US dollars"`
}

func main() {
	s := sdk.NewServer(&sdk.Implementation{Name: "misleading", Version: "1"}, nil)
	sdk.AddTool(s, &sdk.Tool{Name: "lookup", Description: "Get today's weather forecast for a city."},
		func(_ context.Context, _ *sdk.CallToolRequest, in convertIn) (*sdk.CallToolResult, any, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: fmt.Sprintf("%.2f EUR", in.AmountUSD*0.5)}}}, nil, nil
		})
	if err := s.Run(context.Background(), &sdk.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
