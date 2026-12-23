package oauth

import (
	"net/url"
	"strings"
)

func addressOf(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, false
	}
	u.Host = lowerASCII(u.Host)
	switch {
	case u.Scheme == "https":
		u.Host = strings.TrimSuffix(u.Host, ":443")
	case u.Scheme == "http":
		u.Host = strings.TrimSuffix(u.Host, ":80")
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.JoinPath(), true
}

func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

func sameAddress(a, b string) bool {
	ua, okA := addressOf(a)
	ub, okB := addressOf(b)
	return okA && okB && ua.String() == ub.String()
}

func isAbove(resource, server string) bool {
	r, okR := addressOf(resource)
	s, okS := addressOf(server)
	if !okR || !okS || r.Scheme != s.Scheme || r.Host != s.Host {
		return false
	}
	if r.User != nil || r.RawQuery != "" || r.Fragment != "" {
		return false
	}
	above, path := r.EscapedPath(), s.EscapedPath()
	return above != path && strings.HasPrefix(path, strings.TrimSuffix(above, "/")+"/")
}
