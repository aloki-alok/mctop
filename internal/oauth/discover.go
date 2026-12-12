package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

type Discovery struct {
	Server              string                             `json:"server"`
	Challenged          bool                               `json:"challenged"`
	ResourceMetadataURL string                             `json:"resource_metadata_url,omitempty"`
	ChallengeScope      string                             `json:"challenge_scope,omitempty"`
	PRMURL              string                             `json:"prm_url,omitempty"`
	PRM                 *oauthex.ProtectedResourceMetadata `json:"protected_resource,omitempty"`
	PRMError            string                             `json:"prm_error,omitempty"`
	Legacy              bool                               `json:"legacy_origin_auth_server,omitempty"`
	Issuer              string                             `json:"issuer,omitempty"`
	AS                  *oauthex.AuthServerMeta            `json:"authorization_server,omitempty"`
	ASError             string                             `json:"authorization_server_error,omitempty"`
}

const probeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"mctop","version":"auth"}}}`

func Discover(ctx context.Context, server string, c *http.Client) (*Discovery, error) {
	if _, err := originOf(server); err != nil {
		return nil, err
	}
	d := &Discovery{Server: server}
	if err := d.probe(ctx, c); err != nil {
		return nil, err
	}
	var tried []string
	for _, u := range prmURLs(d.ResourceMetadataURL, server) {
		prm, err := fetchPRM(ctx, c, u)
		if err != nil {
			tried = append(tried, err.Error())
			continue
		}
		d.PRMURL, d.PRM = u, prm
		break
	}
	switch {
	case d.PRM == nil:
		d.PRMError = strings.Join(tried, "; ")
		origin, _ := originOf(server)
		if as, err := auth.GetAuthServerMetadata(ctx, origin, c); err == nil && as != nil {
			d.Legacy, d.Issuer, d.AS = true, origin, as
		}
		return d, nil
	case len(d.PRM.AuthorizationServers) == 0:
		d.ASError = "protected resource metadata lists no authorization servers"
		return d, nil
	}
	d.Issuer = d.PRM.AuthorizationServers[0]
	as, err := auth.GetAuthServerMetadata(ctx, d.Issuer, c)
	switch {
	case err != nil:
		d.ASError = err.Error()
	case as == nil:
		d.ASError = "no authorization server metadata at " + d.Issuer
	default:
		d.AS = as
	}
	return d, nil
}

func (d *Discovery) probe(ctx context.Context, c *http.Client) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Server, strings.NewReader(probeBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("reach %s: %w", d.Server, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusUnauthorized {
		return nil
	}
	d.Challenged = true
	challenges, err := oauthex.ParseWWWAuthenticate(resp.Header.Values("WWW-Authenticate"))
	if err != nil {
		return nil
	}
	for _, ch := range challenges {
		if !strings.EqualFold(ch.Scheme, "bearer") {
			continue
		}
		d.ResourceMetadataURL = ch.Params["resource_metadata"]
		d.ChallengeScope = ch.Params["scope"]
	}
	return nil
}

func fetchPRM(ctx context.Context, c *http.Client, u string) (*oauthex.ProtectedResourceMetadata, error) {
	if !secureURL(u) {
		return nil, fmt.Errorf("%s: metadata must be served over https", u)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", u, resp.Status)
	}
	var prm oauthex.ProtectedResourceMetadata
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&prm); err != nil {
		return nil, fmt.Errorf("%s: not JSON metadata: %w", u, err)
	}
	return &prm, nil
}

func prmURLs(fromHeader, server string) []string {
	var out []string
	if fromHeader != "" {
		out = append(out, fromHeader)
	}
	su, err := url.Parse(server)
	if err != nil {
		return out
	}
	mu := url.URL{Scheme: su.Scheme, Host: su.Host}
	if p := strings.Trim(su.Path, "/"); p != "" {
		mu.Path = "/.well-known/oauth-protected-resource/" + p
		out = append(out, mu.String())
	}
	mu.Path = "/.well-known/oauth-protected-resource"
	return append(out, mu.String())
}

func secureURL(u string) bool {
	pu, err := url.Parse(u)
	if err != nil {
		return false
	}
	return pu.Scheme == "https" || pu.Scheme == "http" && isLoopback(pu.Hostname())
}
