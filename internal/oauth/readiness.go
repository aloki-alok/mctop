package oauth

import (
	"net"
	"net/url"
	"slices"
	"strings"
)

type Status string

const (
	Pass Status = "pass"
	Warn Status = "warn"
	Fail Status = "fail"
)

type Check struct {
	ID      string `json:"id"`
	Status  Status `json:"status"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

type Report struct {
	Server      string  `json:"server"`
	NeedsSignIn bool    `json:"needs_sign_in"`
	Checks      []Check `json:"checks"`
}

func Readiness(d *Discovery) Report {
	r := Report{Server: d.Server, NeedsSignIn: d.Challenged || d.PRM != nil || d.Legacy}
	if !r.NeedsSignIn {
		return r
	}
	add := func(c Check) { r.Checks = append(r.Checks, c) }

	add(challengeCheck(d))
	add(prmCheck(d))
	switch {
	case d.PRM != nil:
		add(resourceCheck(d))
	case !d.Legacy:
		add(claudeCheck(r.Checks, false))
		return r
	}
	add(asCheck(d))
	if d.AS != nil {
		add(dcrCheck(d.AS.RegistrationEndpoint != ""))
		add(cimdCheck(d.AS.ClientIDMetadataDocumentSupported, slices.Contains(d.AS.TokenEndpointAuthMethodsSupported, "none")))
		add(registrationCheck(d.AS.RegistrationEndpoint != "" || cimdUsable(d)))
		add(pkceCheck(slices.Contains(d.AS.CodeChallengeMethodsSupported, "S256")))
		add(httpsCheck(d))
		add(refreshCheck(slices.Contains(prmScopes(d), "offline_access") || slices.Contains(d.AS.ScopesSupported, "offline_access"),
			slices.Contains(d.AS.GrantTypesSupported, "refresh_token")))
		add(issCheck(d.AS.AuthorizationResponseIssParameterSupported))
	}
	add(claudeCheck(r.Checks, d.Legacy))
	return r
}

func prmScopes(d *Discovery) []string {
	if d.PRM == nil {
		return nil
	}
	return d.PRM.ScopesSupported
}

func cimdUsable(d *Discovery) bool {
	return d.AS.ClientIDMetadataDocumentSupported && slices.Contains(d.AS.TokenEndpointAuthMethodsSupported, "none")
}

func challengeCheck(d *Discovery) Check {
	switch {
	case d.Challenged && d.ResourceMetadataURL != "":
		return Check{ID: "challenge", Status: Pass, Message: "401 names its metadata: " + d.ResourceMetadataURL}
	case d.Challenged:
		return Check{ID: "challenge", Status: Warn, Message: "401 has no resource_metadata in WWW-Authenticate",
			Fix: `answer 401 with WWW-Authenticate: Bearer resource_metadata="<url of your protected resource metadata>"`}
	default:
		return Check{ID: "challenge", Status: Warn, Message: "an unauthenticated request was not answered with 401",
			Fix: "answer requests without a token with 401 and a WWW-Authenticate header, so clients know to sign in"}
	}
}

func prmCheck(d *Discovery) Check {
	switch {
	case d.PRM != nil:
		return Check{ID: "protected-resource", Status: Pass, Message: "protected resource metadata at " + d.PRMURL}
	case d.Legacy:
		return Check{ID: "protected-resource", Status: Warn, Message: "no protected resource metadata; clients fall back to the 2025-03-26 rule that the server origin is the authorization server",
			Fix: "serve RFC 9728 metadata at /.well-known/oauth-protected-resource/<mcp path>; current clients look there first"}
	}
	return Check{ID: "protected-resource", Status: Fail, Message: "no protected resource metadata (" + d.PRMError + ")",
		Fix: "serve RFC 9728 metadata at /.well-known/oauth-protected-resource/<mcp path>"}
}

func resourceCheck(d *Discovery) Check {
	switch {
	case sameAddress(d.PRM.Resource, d.Server):
		return Check{ID: "resource-match", Status: Pass, Message: "resource is the server URL"}
	case isAbove(d.PRM.Resource, d.Server):
		return Check{ID: "resource-match", Status: Warn, Message: "resource is " + quote(d.PRM.Resource) + ", an address above the server URL " + quote(d.Server) + "; the official MCP SDKs accept that, but Claude's docs ask for an exact match",
			Fix: `set "resource" to exactly ` + quote(d.Server)}
	}
	return Check{ID: "resource-match", Status: Fail, Message: "resource is " + quote(d.PRM.Resource) + ", not the server URL " + quote(d.Server),
		Fix: `set "resource" to exactly ` + quote(d.Server)}
}

func asCheck(d *Discovery) Check {
	if d.AS != nil {
		return Check{ID: "auth-server", Status: Pass, Message: "authorization server metadata for " + d.Issuer}
	}
	return Check{ID: "auth-server", Status: Fail, Message: d.ASError,
		Fix: "serve RFC 8414 metadata at /.well-known/oauth-authorization-server on the issuer, with an issuer value that matches"}
}

func dcrCheck(ok bool) Check {
	if ok {
		return Check{ID: "dcr", Status: Pass, Message: "dynamic client registration offered"}
	}
	return Check{ID: "dcr", Status: Warn, Message: "no registration_endpoint, so clients cannot register themselves with DCR",
		Fix: "offer RFC 7591 registration, or rely on client ID metadata documents"}
}

func cimdCheck(supported, none bool) Check {
	switch {
	case supported && none:
		return Check{ID: "cimd", Status: Pass, Message: "client ID metadata documents accepted"}
	case supported:
		return Check{ID: "cimd", Status: Warn, Message: `client ID metadata documents are on, but "none" is missing from token_endpoint_auth_methods_supported, so public clients skip them`,
			Fix: `add "none" to token_endpoint_auth_methods_supported`}
	default:
		return Check{ID: "cimd", Status: Warn, Message: "client ID metadata documents not offered",
			Fix: "set client_id_metadata_document_supported: true and accept an https client_id URL"}
	}
}

func registrationCheck(ok bool) Check {
	if ok {
		return Check{ID: "registration", Status: Pass, Message: "a new client can register without a person"}
	}
	return Check{ID: "registration", Status: Fail, Message: "a new client cannot register: no DCR and no usable client ID metadata documents",
		Fix: "offer DCR or client ID metadata documents; otherwise every user must paste a client ID by hand"}
}

func pkceCheck(ok bool) Check {
	if ok {
		return Check{ID: "pkce", Status: Pass, Message: "PKCE S256 advertised"}
	}
	return Check{ID: "pkce", Status: Fail, Message: "S256 is missing from code_challenge_methods_supported",
		Fix: `advertise "code_challenge_methods_supported": ["S256"]`}
}

func httpsCheck(d *Discovery) Check {
	endpoints := []string{d.AS.AuthorizationEndpoint, d.AS.TokenEndpoint}
	if d.AS.RegistrationEndpoint != "" {
		endpoints = append(endpoints, d.AS.RegistrationEndpoint)
	}
	var plain, loop []string
	for _, e := range endpoints {
		u, err := url.Parse(e)
		switch {
		case err != nil || u.Scheme == "https":
		case isLoopback(u.Hostname()):
			loop = append(loop, e)
		default:
			plain = append(plain, e)
		}
	}
	switch {
	case len(plain) > 0:
		return Check{ID: "https", Status: Fail, Message: "not HTTPS: " + strings.Join(plain, ", "), Fix: "serve every OAuth endpoint over HTTPS"}
	case len(loop) > 0:
		return Check{ID: "https", Status: Warn, Message: "loopback HTTP, so only local clients can sign in: " + strings.Join(loop, ", "),
			Fix: "use a public HTTPS URL before hosted clients like claude.ai connect"}
	}
	return Check{ID: "https", Status: Pass, Message: "token and authorization endpoints use HTTPS"}
}

func refreshCheck(offline, grant bool) Check {
	switch {
	case offline && grant:
		return Check{ID: "refresh", Status: Pass, Message: "refresh_token grant and offline_access scope offered"}
	case grant:
		return Check{ID: "refresh", Status: Pass, Message: "refresh_token grant offered; offline_access is not listed"}
	case offline:
		return Check{ID: "refresh", Status: Pass, Message: "offline_access scope offered"}
	}
	return Check{ID: "refresh", Status: Warn, Message: "no refresh_token grant and no offline_access scope, so users sign in again when the access token expires",
		Fix: `list "refresh_token" in grant_types_supported, or "offline_access" in scopes_supported, and issue refresh tokens`}
}

func issCheck(ok bool) Check {
	if ok {
		return Check{ID: "iss", Status: Pass, Message: "RFC 9207 iss returned with the code"}
	}
	return Check{ID: "iss", Status: Warn, Message: "RFC 9207 iss not advertised, so clients cannot rule out a mix-up attack",
		Fix: "return iss in the authorization response and set authorization_response_iss_parameter_supported: true"}
}

var claudeNeeds = []struct{ id, need string }{
	{"protected-resource", "protected resource metadata"},
	{"challenge", "a 401 that names resource_metadata"},
	{"resource-match", "a resource value equal to the server URL"},
	{"auth-server", "authorization server metadata"},
	{"pkce", "PKCE S256"},
	{"https", "public HTTPS endpoints"},
	{"registration", "DCR or client ID metadata documents"},
}

func claudeCheck(checks []Check, legacy bool) Check {
	got := make(map[string]Status, len(checks))
	for _, c := range checks {
		got[c.ID] = c.Status
	}
	mayRefuse := false
	for _, n := range claudeNeeds {
		if legacy && (n.id == "protected-resource" || n.id == "challenge" || n.id == "resource-match") {
			continue
		}
		if n.id == "resource-match" && got[n.id] == Warn {
			mayRefuse = true
			continue
		}
		if s, ok := got[n.id]; !ok || s != Pass {
			return Check{ID: "claude.ai", Status: Fail, Message: "claude.ai cannot sign in on its own: it needs " + n.need,
				Fix: "fix the " + n.id + " check above"}
		}
	}
	if legacy {
		return Check{ID: "claude.ai", Status: Warn, Message: "claude.ai may sign in through the 2025-03-26 fallback, but its connector docs list protected resource metadata as required",
			Fix: "fix the protected-resource check above"}
	}
	if mayRefuse {
		return Check{ID: "claude.ai", Status: Warn, Message: "claude.ai may refuse to sign in: its connector docs ask for a resource value equal to the server URL",
			Fix: "fix the resource-match check above"}
	}
	return Check{ID: "claude.ai", Status: Pass, Message: "the server advertises everything claude.ai needs to sign in (from metadata; no sign-in was tried)"}
}

func addressOf(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, false
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	if u.Path == "" {
		u.Path = "/"
	}
	return u, true
}

func sameAddress(a, b string) bool {
	ua, okA := addressOf(a)
	ub, okB := addressOf(b)
	return okA && okB && ua.String() == ub.String()
}

func isAbove(resource, server string) bool {
	r, okR := addressOf(resource)
	s, okS := addressOf(server)
	if !okR || !okS || r.Scheme != s.Scheme || r.Host != s.Host || r.RawQuery != "" {
		return false
	}
	return len(s.Path) >= len(r.Path) && strings.HasPrefix(s.Path+"/", strings.TrimSuffix(r.Path, "/")+"/")
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func quote(s string) string { return `"` + s + `"` }
