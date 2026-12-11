package spec

import (
	"bytes"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Spec struct {
	Server Server `yaml:"server"`
	Expect Expect `yaml:"expect,omitempty"`
	Checks Checks `yaml:"checks,omitempty"`
	Calls  []Call `yaml:"calls,omitempty"`
}

type Server struct {
	Command string            `yaml:"command,omitempty"`
	URL     string            `yaml:"url,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty"`
	SSE     bool              `yaml:"sse,omitempty"`
}

type Expect struct {
	Tools   []string       `yaml:"tools,omitempty"`
	Schemas map[string]any `yaml:"schemas,omitempty"`
}

type Call struct {
	Tool   string         `yaml:"tool"`
	Args   map[string]any `yaml:"args,omitempty"`
	Assert Assert         `yaml:"assert,omitempty"`
}

type Assert struct {
	NotError  *bool  `yaml:"not_error,omitempty"`
	Contains  string `yaml:"contains,omitempty"`
	MaxTokens int    `yaml:"max_tokens,omitempty"`
}

func (s Server) Target() string {
	if s.URL != "" {
		return s.URL
	}
	return s.Command
}

func Load(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	var s Spec
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for k, v := range s.Server.Headers {
		s.Server.Headers[k] = os.ExpandEnv(v)
	}
	if err := s.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &s, nil
}

func (s Spec) validate() error {
	switch {
	case s.Server.Command == "" && s.Server.URL == "":
		return fmt.Errorf("server needs a command or a url")
	case s.Server.Command != "" && s.Server.URL != "":
		return fmt.Errorf("server has both command and url; set one")
	}
	for i, c := range s.Calls {
		if c.Tool == "" {
			return fmt.Errorf("calls[%d] is missing a tool", i)
		}
		if c.Assert.MaxTokens < 0 {
			return fmt.Errorf("calls[%d].assert.max_tokens must be positive", i)
		}
	}
	return nil
}
