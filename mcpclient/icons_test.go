package mcpclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aloki-alok/mctop/mcpclient"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestIconsAreTheOnesTheServerAdvertises(t *testing.T) {
	want := sdk.Icon{Source: "https://example.com/logo.png", MIMEType: "image/png"}
	srv := sdk.NewServer(&sdk.Implementation{Name: "s", Version: "1", Icons: []sdk.Icon{want}}, nil)
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	defer ts.Close()

	c, err := mcpclient.Connect(context.Background(), ts.URL, mcpclient.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	got := c.Icons()
	if len(got) != 1 || got[0].Source != want.Source || got[0].MIMEType != want.MIMEType {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
