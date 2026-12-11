package eval

import (
	"bytes"
	"fmt"
	"os"

	"github.com/aloki-alok/mctop/internal/spec"
	"gopkg.in/yaml.v3"
)

const (
	defaultRuns     = 5
	defaultMaxSteps = 10
)

type Suite struct {
	Server spec.Server      `yaml:"server"`
	Runs   int              `yaml:"runs,omitempty"`
	Prices map[string]Price `yaml:"prices,omitempty"`
	Tasks  []Task           `yaml:"tasks"`
}

type Task struct {
	Name     string `yaml:"name"`
	Prompt   string `yaml:"prompt"`
	Expect   Expect `yaml:"expect,omitempty"`
	MaxSteps int    `yaml:"max_steps,omitempty"`
	Reset    string `yaml:"reset,omitempty"`
}

type Expect struct {
	Tools          []string   `yaml:"tools,omitempty"`
	AnswerContains string     `yaml:"answer_contains,omitempty"`
	Check          *spec.Call `yaml:"check,omitempty"`
}

func Load(path string) (*Suite, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var s Suite
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for k, v := range s.Server.Headers {
		s.Server.Headers[k] = os.ExpandEnv(v)
	}
	if err := s.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.Runs == 0 {
		s.Runs = defaultRuns
	}
	for i := range s.Tasks {
		if s.Tasks[i].MaxSteps == 0 {
			s.Tasks[i].MaxSteps = defaultMaxSteps
		}
	}
	return &s, nil
}

func (s Suite) validate() error {
	switch {
	case s.Server.Command == "" && s.Server.URL == "":
		return fmt.Errorf("server needs a command or a url")
	case s.Server.Command != "" && s.Server.URL != "":
		return fmt.Errorf("server has both command and url; set one")
	case len(s.Tasks) == 0:
		return fmt.Errorf("no tasks")
	case s.Runs < 0:
		return fmt.Errorf("runs must be positive")
	}
	seen := map[string]bool{}
	for i, t := range s.Tasks {
		switch {
		case t.Name == "":
			return fmt.Errorf("tasks[%d] is missing a name", i)
		case seen[t.Name]:
			return fmt.Errorf("task %q appears twice", t.Name)
		case t.MaxSteps < 0:
			return fmt.Errorf("task %q has a negative max_steps", t.Name)
		case t.Prompt == "":
			return fmt.Errorf("task %q is missing a prompt", t.Name)
		case t.Expect.Check != nil && t.Expect.Check.Tool == "":
			return fmt.Errorf("task %q has a check with no tool", t.Name)
		case len(t.Expect.Tools) == 0 && t.Expect.AnswerContains == "":
			return fmt.Errorf("task %q needs expect.tools or expect.answer_contains, or every run passes", t.Name)
		}
		seen[t.Name] = true
	}
	return nil
}
