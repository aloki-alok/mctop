package oauth

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const srv = "https://api.example.com/mcp"

func readyDiscovery() *Discovery {
	return &Discovery{
		Server:              srv,
		Challenged:          true,
		ResourceMetadataURL: "https://api.example.com/.well-known/oauth-protected-resource/mcp",
		PRMURL:              "https://api.example.com/.well-known/oauth-protected-resource/mcp",
		PRM: &oauthex.ProtectedResourceMetadata{
			Resource:             srv,
			AuthorizationServers: []string{"https://auth.example.com"},
			ScopesSupported:      []string{"read", "offline_access"},
		},
		Issuer: "https://auth.example.com",
		AS: &oauthex.AuthServerMeta{
			Issuer:                                     "https://auth.example.com",
			AuthorizationEndpoint:                      "https://auth.example.com/authorize",
			TokenEndpoint:                              "https://auth.example.com/token",
			RegistrationEndpoint:                       "https://auth.example.com/register",
			CodeChallengeMethodsSupported:              []string{"S256"},
			TokenEndpointAuthMethodsSupported:          []string{"none", "client_secret_post"},
			ClientIDMetadataDocumentSupported:          true,
			AuthorizationResponseIssParameterSupported: true,
		},
	}
}

func statusOf(t *testing.T, r Report, id string) Check {
	t.Helper()
	for _, c := range r.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no %q check in %+v", id, r.Checks)
	return Check{}
}

func TestReadinessServerWithoutSignIn(t *testing.T) {
	r := Readiness(&Discovery{Server: srv})
	if r.NeedsSignIn || len(r.Checks) != 0 {
		t.Fatalf("open server should need no sign-in and no checks: %+v", r)
	}
}

func TestReadinessReadyServerPassesEverything(t *testing.T) {
	r := Readiness(readyDiscovery())
	if !r.NeedsSignIn {
		t.Fatal("challenged server needs sign-in")
	}
	for _, c := range r.Checks {
		if c.Status != Pass {
			t.Errorf("%s: %s %s", c.ID, c.Status, c.Message)
		}
	}
}

func TestReadinessFindings(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Discovery)
		id     string
		want   Status
		claude Status
	}{
		{"no registration at all", func(d *Discovery) {
			d.AS.RegistrationEndpoint = ""
			d.AS.ClientIDMetadataDocumentSupported = false
		}, "registration", Fail, Fail},
		{"dcr only still lets claude.ai in", func(d *Discovery) {
			d.AS.ClientIDMetadataDocumentSupported = false
		}, "cimd", Warn, Pass},
		{"cimd without the none auth method is unusable", func(d *Discovery) {
			d.AS.TokenEndpointAuthMethodsSupported = []string{"client_secret_basic"}
		}, "cimd", Warn, Pass},
		{"cimd only still lets claude.ai in", func(d *Discovery) {
			d.AS.RegistrationEndpoint = ""
		}, "dcr", Warn, Pass},
		{"resource names another host", func(d *Discovery) {
			d.PRM.Resource = "https://other.example.com/mcp"
		}, "resource-match", Fail, Fail},
		{"resource names a sibling path", func(d *Discovery) {
			d.PRM.Resource = "https://api.example.com/mc"
		}, "resource-match", Fail, Fail},
		{"resource is the origin above the server url", func(d *Discovery) {
			d.PRM.Resource = "https://api.example.com"
		}, "resource-match", Warn, Warn},
		{"resource above the server url does not hide a missing registration", func(d *Discovery) {
			d.PRM.Resource = "https://api.example.com"
			d.AS.RegistrationEndpoint = ""
			d.AS.ClientIDMetadataDocumentSupported = false
		}, "registration", Fail, Fail},
		{"a slash after a bare host is the same address", func(d *Discovery) {
			d.Server, d.PRM.Resource = "https://api.example.com", "https://api.example.com/"
		}, "resource-match", Pass, Pass},
		{"token endpoint over plain http", func(d *Discovery) {
			d.AS.TokenEndpoint = "http://auth.example.com/token"
		}, "https", Fail, Fail},
		{"loopback http is only a warning", func(d *Discovery) {
			d.AS.TokenEndpoint = "http://127.0.0.1:9000/token"
		}, "https", Warn, Fail},
		{"no S256 pkce", func(d *Discovery) {
			d.AS.CodeChallengeMethodsSupported = []string{"plain"}
		}, "pkce", Fail, Fail},
		{"no offline_access and no refresh_token grant", func(d *Discovery) {
			d.PRM.ScopesSupported = []string{"read"}
			d.AS.GrantTypesSupported = []string{"authorization_code"}
		}, "refresh", Warn, Pass},
		{"refresh_token grant without offline_access", func(d *Discovery) {
			d.PRM.ScopesSupported = []string{"read"}
			d.AS.GrantTypesSupported = []string{"authorization_code", "refresh_token"}
		}, "refresh", Pass, Pass},
		{"offline_access listed by the auth server counts", func(d *Discovery) {
			d.PRM.ScopesSupported = nil
			d.AS.ScopesSupported = []string{"offline_access"}
		}, "refresh", Pass, Pass},
		{"no iss parameter", func(d *Discovery) {
			d.AS.AuthorizationResponseIssParameterSupported = false
		}, "iss", Warn, Pass},
		{"401 without resource_metadata", func(d *Discovery) {
			d.ResourceMetadataURL = ""
		}, "challenge", Warn, Fail},
		{"no protected resource metadata", func(d *Discovery) {
			d.PRM, d.PRMURL, d.AS, d.Issuer = nil, "", nil, ""
			d.PRMError = "https://api.example.com/.well-known/oauth-protected-resource: 404 Not Found"
		}, "protected-resource", Fail, Fail},
		{"2025-03-26 fallback to the server origin", func(d *Discovery) {
			d.PRM, d.PRMURL, d.ResourceMetadataURL = nil, "", ""
			d.Legacy, d.Issuer = true, "https://api.example.com"
			d.AS.Issuer = "https://api.example.com"
			d.AS.AuthorizationEndpoint = "https://api.example.com/authorize"
			d.AS.TokenEndpoint = "https://api.example.com/token"
			d.AS.RegistrationEndpoint = "https://api.example.com/register"
		}, "protected-resource", Warn, Warn},
		{"auth server metadata missing", func(d *Discovery) {
			d.AS = nil
			d.ASError = "no authorization server metadata at https://auth.example.com"
		}, "auth-server", Fail, Fail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := readyDiscovery()
			tc.mutate(d)
			r := Readiness(d)
			if c := statusOf(t, r, tc.id); c.Status != tc.want {
				t.Fatalf("%s: got %s (%s), want %s", tc.id, c.Status, c.Message, tc.want)
			}
			if c := statusOf(t, r, "claude.ai"); c.Status != tc.claude {
				t.Fatalf("claude.ai: got %s (%s), want %s", c.Status, c.Message, tc.claude)
			}
			for _, c := range r.Checks {
				if c.Status != Pass && c.Fix == "" {
					t.Errorf("%s is %s but has no fix", c.ID, c.Status)
				}
			}
		})
	}
}

func TestReadinessClaudeNamesTheFirstBlocker(t *testing.T) {
	d := readyDiscovery()
	d.AS.CodeChallengeMethodsSupported = nil
	c := statusOf(t, Readiness(d), "claude.ai")
	if !strings.Contains(c.Message, "S256") {
		t.Fatalf("claude.ai verdict should name the blocker: %q", c.Message)
	}
}

func TestReadinessComparesResourceAddresses(t *testing.T) {
	cases := []struct {
		resource, server string
		want             Status
	}{
		{"https://x.com/", "https://x.com", Pass},
		{"https://X.com/mcp", "https://x.com/mcp", Pass},
		{"https://x.com:443/mcp", "https://x.com/mcp", Pass},
		{"http://x.com:80/mcp", "http://x.com/mcp", Pass},
		{"https://x.com//mcp", "https://x.com//mcp", Pass},
		{"https://x.com/api", "https://x.com/api/mcp", Warn},
		{"https://x.com/api/", "https://x.com/api/mcp", Warn},
		{"https://x.com/mcp", "https://x.com/mcp/", Warn},
		{"https://x.com", "https://x.com?k=1", Warn},
		{"https://x.com", "https://u@x.com", Warn},
		{"https://x.com/mcp", "https://x.com/mcp?k=1", Warn},
		{"https://x.com/mcp/", "https://x.com/mcp", Fail},
		{"https://x.com/admin/..", "https://x.com/mcp", Fail},
		{"https://x.com/admin/%2e%2e", "https://x.com/mcp", Fail},
		{"https://x.com/./mcp", "https://x.com/mcp", Fail},
		{"https://x.com//mcp", "https://x.com/mcp", Fail},
		{"https://x.com/a", "https://x.com/a/%2e%2e/mcp", Fail},
		{"https://x.com/a", "https://x.com/a/../mcp", Fail},
		{"https://x.com/a%2Fb", "https://x.com/a/b/c", Fail},
		{"https://x.com/MCP", "https://x.com/mcp", Fail},
		{"https://x.com:8443/", "https://x.com/mcp", Fail},
		{"http://x.com/", "https://x.com/mcp", Fail},
		{"https://u@x.com/", "https://x.com/mcp", Fail},
		{"https://x.com/#f", "https://x.com/mcp", Fail},
		{"https://x.com/?a=1", "https://x.com/mcp", Fail},
		{"https://ap\u0130.x.com/mcp", "https://api.x.com/mcp", Fail},
		{"", "https://x.com/mcp", Fail},
	}
	for _, c := range cases {
		d := readyDiscovery()
		d.Server, d.PRM.Resource = c.server, c.resource
		r := Readiness(d)
		for _, id := range []string{"resource-match", "claude.ai"} {
			if got := statusOf(t, r, id); got.Status != c.want {
				t.Errorf("resource %q for server %q: %s is %s, want %s", c.resource, c.server, id, got.Status, c.want)
			}
		}
	}
}
