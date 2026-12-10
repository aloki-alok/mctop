package tool

import (
	"path"
	"strings"

	"github.com/aloki-alok/mctop/internal/gen/openapi"
)

type Filter struct {
	Include []string
	Tags    []string
}

func (f Filter) Empty() bool {
	return len(f.Include) == 0 && len(f.Tags) == 0
}

func (f Filter) matches(name string, op openapi.Operation) bool {
	if f.Empty() {
		return true
	}
	for _, pat := range f.Include {
		if matchInclude(pat, name, op.OperationID, op.Path) {
			return true
		}
	}
	for _, tag := range f.Tags {
		for _, t := range op.Tags {
			if strings.EqualFold(tag, t) {
				return true
			}
		}
	}
	return false
}

func matchInclude(pat string, candidates ...string) bool {
	glob := strings.Contains(pat, "*")
	lowerPat := strings.ToLower(pat)
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if glob {
			if ok, _ := path.Match(pat, c); ok {
				return true
			}
			continue
		}
		if strings.Contains(strings.ToLower(c), lowerPat) {
			return true
		}
	}
	return false
}
