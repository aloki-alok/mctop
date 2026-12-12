package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeAuth struct {
	header  bool
	open    bool
	prmPath string
	asPath  string
}

func (f fakeAuth) start(t *testing.T) *httptest.Server {
	t.Helper()
	var base string
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if f.open {
			w.WriteHeader(http.StatusOK)
			return
		}
		if f.header {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+f.prmPath+`", scope="read"`)
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	if f.prmPath != "" {
		mux.HandleFunc(f.prmPath, func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resource":              base + "/mcp",
				"authorization_servers": []string{base + "/tenant"},
			})
		})
	}
	asPath, issuerPath := "/.well-known/oauth-authorization-server/tenant", "/tenant"
	if f.asPath != "" {
		asPath, issuerPath = f.asPath, ""
	}
	mux.HandleFunc(asPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                           base + issuerPath,
			"authorization_endpoint":           base + "/tenant/authorize",
			"token_endpoint":                   base + "/tenant/token",
			"code_challenge_methods_supported": []string{"S256"},
		})
	})
	s := httptest.NewServer(mux)
	base = s.URL
	t.Cleanup(s.Close)
	return s
}

func TestDiscoverFollowsTheChallengeHeader(t *testing.T) {
	s := fakeAuth{header: true, prmPath: "/meta/custom"}.start(t)
	d, err := Discover(context.Background(), s.URL+"/mcp", s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if !d.Challenged || d.ChallengeScope != "read" || d.PRMURL != s.URL+"/meta/custom" {
		t.Fatalf("did not follow the header: %+v", d)
	}
	if d.AS == nil || d.Issuer != s.URL+"/tenant" {
		t.Fatalf("issuer with a path not discovered: %+v", d)
	}
}

func TestDiscoverFallsBackToThePathWellKnown(t *testing.T) {
	s := fakeAuth{prmPath: "/.well-known/oauth-protected-resource/mcp"}.start(t)
	d, err := Discover(context.Background(), s.URL+"/mcp", s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if d.PRMURL != s.URL+"/.well-known/oauth-protected-resource/mcp" || d.ResourceMetadataURL != "" {
		t.Fatalf("path well-known not used: %+v", d)
	}
}

func TestDiscoverFallsBackToTheRootWellKnown(t *testing.T) {
	s := fakeAuth{prmPath: "/.well-known/oauth-protected-resource"}.start(t)
	d, err := Discover(context.Background(), s.URL+"/mcp", s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if d.PRMURL != s.URL+"/.well-known/oauth-protected-resource" {
		t.Fatalf("root well-known not used: %+v", d)
	}
}

func TestDiscoverFallsBackToTheServerOriginAsAuthServer(t *testing.T) {
	s := fakeAuth{asPath: "/.well-known/oauth-authorization-server"}.start(t)
	d, err := Discover(context.Background(), s.URL+"/mcp", s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if d.PRM != nil || !d.Legacy || d.AS == nil || d.Issuer != s.URL {
		t.Fatalf("origin fallback not used: %+v", d)
	}
}

func TestDiscoverRefusesPlainHTTPMetadataOffLoopback(t *testing.T) {
	if _, err := fetchPRM(context.Background(), http.DefaultClient, "http://169.254.169.254/latest/meta-data"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("want an https error, got %v", err)
	}
}

func TestDiscoverOpenServer(t *testing.T) {
	s := fakeAuth{open: true}.start(t)
	d, err := Discover(context.Background(), s.URL+"/mcp", s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if d.Challenged || d.PRM != nil || Readiness(d).NeedsSignIn {
		t.Fatalf("open server reported as needing sign-in: %+v", d)
	}
}

func TestDiscoverReportsMissingMetadata(t *testing.T) {
	s := fakeAuth{}.start(t)
	d, err := Discover(context.Background(), s.URL+"/mcp", s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if d.PRM != nil || d.PRMError == "" {
		t.Fatalf("missing metadata not reported: %+v", d)
	}
}
