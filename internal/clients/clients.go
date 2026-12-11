package clients

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Kind int

const (
	ToolCount Kind = iota
	NoToolCap
	NameLength
	PrefixedNameLength
	DescriptionLength
	InstructionsRead
	AnyTransport
	PublicHTTPS
	PublicURL
	NoSSE
)

var areas = []string{"tools", "names", "descriptions", "instructions", "transport"}

func (k Kind) area() string {
	switch k {
	case ToolCount, NoToolCap:
		return "tools"
	case NameLength, PrefixedNameLength:
		return "names"
	case DescriptionLength:
		return "descriptions"
	case InstructionsRead:
		return "instructions"
	default:
		return "transport"
	}
}

type Limit struct {
	Kind    Kind
	Max     int
	Source  string
	Checked string
}

type Client struct {
	Name   string
	Note   string
	Limits []Limit
}

type Server struct {
	Name         string
	Target       string
	SSE          bool
	Instructions string
	Tools        []*sdk.Tool
}

type Break struct {
	Message string `json:"message"`
	Fix     string `json:"fix"`
	Source  string `json:"source"`
}

type Status string

const (
	Works   Status = "works"
	Unknown Status = "unknown"
	Breaks  Status = "limit"
)

type Result struct {
	Client  string   `json:"client"`
	Breaks  []Break  `json:"breaks"`
	Unknown []string `json:"unknown"`
	Note    string   `json:"note,omitempty"`
}

func (r Result) Status() Status {
	switch {
	case len(r.Breaks) > 0:
		return Breaks
	case len(r.Unknown) > 0:
		return Unknown
	default:
		return Works
	}
}

func (r Result) MarshalJSON() ([]byte, error) {
	type fields Result
	return json.Marshal(struct {
		Status Status `json:"status"`
		fields
	}{r.Status(), fields(r)})
}

func Check(s Server) []Result {
	out := make([]Result, 0, len(table))
	for _, c := range table {
		r := Result{Client: c.Name, Breaks: []Break{}, Unknown: []string{}, Note: c.Note}
		known := map[string]bool{}
		for _, l := range c.Limits {
			known[l.Kind.area()] = true
			for _, b := range l.check(c.Name, s) {
				b.Source = l.Source
				r.Breaks = append(r.Breaks, b)
			}
		}
		for _, a := range areas {
			if !known[a] {
				r.Unknown = append(r.Unknown, a)
			}
		}
		out = append(out, r)
	}
	return out
}

func (l Limit) check(client string, s Server) []Break {
	switch l.Kind {
	case ToolCount:
		if len(s.Tools) > l.Max {
			return []Break{{
				Message: fmt.Sprintf("%d tools; %s takes at most %d", len(s.Tools), client, l.Max),
				Fix:     "split the server, or let users turn off groups of tools",
			}}
		}
	case NameLength:
		return eachTool(s.Tools, func(t *sdk.Tool) *Break {
			if utf8.RuneCountInString(t.Name) <= l.Max {
				return nil
			}
			return &Break{
				Message: fmt.Sprintf("tool %s has a %d-char name; %s drops names over %d", short(t.Name), utf8.RuneCountInString(t.Name), client, l.Max),
				Fix:     fmt.Sprintf("shorten the name to %d chars or fewer", l.Max),
			}
		})
	case PrefixedNameLength:
		prefix := "mcp_" + s.Name + "_"
		return eachTool(s.Tools, func(t *sdk.Tool) *Break {
			full := utf8.RuneCountInString(prefix + t.Name)
			if full <= l.Max {
				return nil
			}
			return &Break{
				Message: fmt.Sprintf("tool %s is %d chars as %s<tool>; %s cuts it at %d", short(t.Name), full, prefix, client, l.Max),
				Fix:     fmt.Sprintf("keep server and tool names together under %d chars", l.Max-len("mcp__")),
			}
		})
	case DescriptionLength:
		return eachTool(s.Tools, func(t *sdk.Tool) *Break {
			if utf8.RuneCountInString(t.Description) <= l.Max {
				return nil
			}
			return &Break{
				Message: fmt.Sprintf("tool %s has a %d-char description; %s cuts it at %d", short(t.Name), utf8.RuneCountInString(t.Description), client, l.Max),
				Fix:     "lead with what the tool does and when to use it, and move detail into parameter descriptions",
			}
		})
	case InstructionsRead:
		if utf8.RuneCountInString(s.Instructions) > l.Max {
			return []Break{{
				Message: fmt.Sprintf("instructions are %d chars; %s reads the first %d", utf8.RuneCountInString(s.Instructions), client, l.Max),
				Fix:     fmt.Sprintf("put what an agent must know in the first %d chars", l.Max),
			}}
		}
	case PublicHTTPS:
		if why := notPublic(s.Target, true); why != "" {
			return []Break{{
				Message: fmt.Sprintf("%s needs a public HTTPS URL on port 443; %s", client, why),
				Fix:     "deploy the server behind HTTPS on port 443 at a public host",
			}}
		}
	case PublicURL:
		if why := notPublic(s.Target, false); why != "" {
			return []Break{{
				Message: fmt.Sprintf("%s needs a public URL; %s", client, why),
				Fix:     "deploy the server at a public HTTP or HTTPS address",
			}}
		}
	case NoSSE:
		if s.SSE {
			return []Break{{
				Message: fmt.Sprintf("this server speaks only HTTP+SSE; %s speaks stdio and Streamable HTTP", client),
				Fix:     "serve Streamable HTTP, which every current MCP SDK supports",
			}}
		}
	}
	return nil
}

func eachTool(tools []*sdk.Tool, check func(*sdk.Tool) *Break) []Break {
	var out []Break
	for _, t := range tools {
		if b := check(t); b != nil {
			out = append(out, *b)
		}
	}
	return out
}

func short(name string) string {
	r := []rune(name)
	if len(r) <= 40 {
		return name
	}
	return string(r[:37]) + "..."
}

func notPublic(target string, needHTTPS bool) string {
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		return "this server runs over stdio"
	}
	u, err := url.Parse(target)
	if err != nil {
		return "the URL does not parse"
	}
	host := u.Hostname()
	if isPrivateHost(host) {
		return host + " is not reachable from the internet"
	}
	if needHTTPS && u.Scheme != "https" {
		return "this URL is plain HTTP"
	}
	if needHTTPS && u.Port() != "" && u.Port() != "443" {
		return "this URL uses port " + u.Port()
	}
	return ""
}

var (
	privateSuffixes = []string{".localhost", ".local", ".internal", ".lan", ".home.arpa"}
	sharedAddresses = netip.MustParsePrefix("100.64.0.0/10")
)

func isPrivateHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || sharedAddresses.Contains(ip)
	}
	return looksNumeric(host) || !strings.Contains(host, ".") || slices.ContainsFunc(privateSuffixes, func(s string) bool { return strings.HasSuffix(host, s) })
}

func looksNumeric(host string) bool {
	return strings.Trim(host, "0123456789.") == ""
}
