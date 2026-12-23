package oauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"
)

func Login(ctx context.Context, server string) (*Creds, error) {
	d, err := Discover(ctx, server, http.DefaultClient)
	if err != nil {
		return nil, err
	}
	if d.AS == nil {
		return nil, fmt.Errorf("discover authorization server: %s%s (run: mctop auth %s)", d.ASError, d.PRMError, server)
	}
	meta := d.AS
	resource, scopes := server, strings.Fields(d.ChallengeScope)
	if d.PRM != nil {
		if !isServerOrOrigin(d.PRM.Resource, server) {
			return nil, fmt.Errorf("the server's metadata asks for a token for %q, not for %q; refusing to log in", d.PRM.Resource, server)
		}
		resource = d.PRM.Resource
		if len(scopes) == 0 {
			scopes = d.PRM.ScopesSupported
		}
	}
	if meta.RegistrationEndpoint == "" {
		return nil, fmt.Errorf("authorization server does not support dynamic client registration")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("open callback listener: %w", err)
	}
	defer listener.Close()
	redirect := fmt.Sprintf("http://%s/callback", listener.Addr().String())

	reg, err := oauthex.RegisterClient(ctx, meta.RegistrationEndpoint, &oauthex.ClientRegistrationMetadata{
		ClientName:              "mctop",
		RedirectURIs:            []string{redirect},
		GrantTypes:              []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "none",
		Scope:                   strings.Join(scopes, " "),
	}, http.DefaultClient)
	if err != nil {
		return nil, fmt.Errorf("register client: %w", err)
	}

	conf := &oauth2.Config{
		ClientID:    reg.ClientID,
		RedirectURL: redirect,
		Scopes:      scopes,
		Endpoint:    oauth2.Endpoint{AuthURL: meta.AuthorizationEndpoint, TokenURL: meta.TokenEndpoint},
	}

	verifier := oauth2.GenerateVerifier()
	state, err := randomState()
	if err != nil {
		return nil, err
	}
	resourceParam := oauth2.SetAuthURLParam("resource", resource)
	authURL := conf.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier), resourceParam)

	code, err := awaitCode(ctx, listener, state, authURL, func(iss string) error {
		return checkIssuer(iss, d.Issuer, meta.AuthorizationResponseIssParameterSupported)
	})
	if err != nil {
		return nil, err
	}

	token, err := conf.Exchange(ctx, code, oauth2.VerifierOption(verifier), resourceParam)
	if err != nil {
		return nil, fmt.Errorf("exchange code for token: %w", err)
	}

	return &Creds{
		ClientID: reg.ClientID,
		AuthURL:  meta.AuthorizationEndpoint,
		TokenURL: meta.TokenEndpoint,
		Scopes:   scopes,
		Resource: resource,
		Token:    token,
	}, nil
}

func (c *Creds) AccessToken(ctx context.Context) (token string, changed bool, err error) {
	conf := &oauth2.Config{
		ClientID: c.ClientID,
		Scopes:   c.Scopes,
		Endpoint: oauth2.Endpoint{AuthURL: c.AuthURL, TokenURL: c.TokenURL},
	}
	fresh, err := conf.TokenSource(ctx, c.Token).Token()
	if err != nil {
		return "", false, err
	}
	changed = fresh.AccessToken != c.Token.AccessToken
	c.Token = fresh
	return fresh.AccessToken, changed, nil
}

func originOf(server string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid server url %q", server)
	}
	return u.Scheme + "://" + u.Host, nil
}

func randomState() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func checkIssuer(iss, want string, supported bool) error {
	switch {
	case iss == "" && supported:
		return fmt.Errorf("the authorization server advertises RFC 9207 but sent no iss with the code")
	case iss == "":
		return nil
	case strings.TrimSuffix(iss, "/") != strings.TrimSuffix(want, "/"):
		return fmt.Errorf("the code came from issuer %q, not %q: possible mix-up attack", iss, want)
	}
	return nil
}

func isServerOrOrigin(resource, server string) bool {
	origin, err := originOf(server)
	return err == nil && (sameAddress(resource, server) || sameAddress(resource, origin))
}
