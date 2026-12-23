package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func fakeProvider(t *testing.T, sendIss, resource string) *httptest.Server {
	t.Helper()
	var base string
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource/mcp"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) {
		res := base + "/mcp"
		if resource != "" {
			res = resource
		}
		writeJSON(w, map[string]any{"resource": res, "authorization_servers": []string{base}, "scopes_supported": []string{"read"}})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
			"registration_endpoint": base + "/register", "code_challenge_methods_supported": []string{"S256"},
			"authorization_response_iss_parameter_supported": true,
		})
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "c1", "redirect_uris": []string{"http://127.0.0.1/callback"}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("resource") != base+"/mcp" {
			http.Error(w, "wrong resource "+q.Get("resource"), http.StatusBadRequest)
			return
		}
		back := url.Values{"code": {"the-code"}, "state": {q.Get("state")}}
		if sendIss != "" {
			back.Set("iss", strings.ReplaceAll(sendIss, "BASE", base))
		}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"access_token": "tok", "token_type": "Bearer", "refresh_token": "ref", "expires_in": 3600})
	})
	s := httptest.NewServer(mux)
	base = s.URL
	t.Cleanup(s.Close)
	return s
}

func loginWithFakeBrowser(t *testing.T, sendIss string, resource ...string) (*Creds, error) {
	t.Helper()
	s := fakeProvider(t, sendIss, strings.Join(resource, ""))
	prev := openBrowser
	openBrowser = func(u string) {
		go func() {
			if resp, err := http.Get(u); err == nil {
				resp.Body.Close()
			}
		}()
	}
	t.Cleanup(func() { openBrowser = prev })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Login(ctx, s.URL+"/mcp")
}

func TestLoginWithMatchingIssuer(t *testing.T) {
	creds, err := loginWithFakeBrowser(t, "BASE")
	if err != nil {
		t.Fatal(err)
	}
	if creds.Token.AccessToken != "tok" || creds.ClientID != "c1" || !strings.HasSuffix(creds.Resource, "/mcp") {
		t.Fatalf("unexpected creds: %+v", creds)
	}
}

func TestLoginRefusesATokenForAnotherResource(t *testing.T) {
	if _, err := loginWithFakeBrowser(t, "BASE", "https://victim.example.com/api"); err == nil || !strings.Contains(err.Error(), "victim.example.com") {
		t.Fatalf("want a resource mismatch error, got %v", err)
	}
}

func TestLoginRejectsAMissingIssuerWhenAdvertised(t *testing.T) {
	if _, err := loginWithFakeBrowser(t, ""); err == nil || !strings.Contains(err.Error(), "RFC 9207") {
		t.Fatalf("want an RFC 9207 error, got %v", err)
	}
}

func TestLoginRejectsAnotherIssuer(t *testing.T) {
	if _, err := loginWithFakeBrowser(t, "https://evil.example.com"); err == nil || !strings.Contains(err.Error(), "mix-up") {
		t.Fatalf("want a mix-up error, got %v", err)
	}
}

func TestLoginAcceptsATokenOnlyForTheServerOrItsOrigin(t *testing.T) {
	cases := []struct {
		resource, server string
		want             bool
	}{
		{"https://api.example.com/mcp", "https://api.example.com/mcp", true},
		{"https://api.example.com", "https://api.example.com/mcp", true},
		{"https://api.example.com/", "https://api.example.com/mcp", true},
		{"https://api.example.com/", "https://api.example.com", true},
		{"https://api.example.com/other", "https://api.example.com/mcp", false},
		{"https://other.example.com/", "https://api.example.com", false},
		{"http://api.example.com/", "https://api.example.com", false},
		{"", "https://api.example.com", false},
	}
	for _, c := range cases {
		if got := isServerOrOrigin(c.resource, c.server); got != c.want {
			t.Errorf("resource %q for server %q: got %v, want %v", c.resource, c.server, got, c.want)
		}
	}
}
