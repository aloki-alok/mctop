package eval

import (
	"encoding/json"
	"fmt"
	"os"
)

const floatSlack = 1e-9

type Limits struct {
	MaxDrop     float64
	MaxCostRise float64
}

type Regression struct {
	Task   string `json:"task"`
	Model  string `json:"model"`
	Fault  Fault  `json:"fault,omitempty"`
	Detail string `json:"detail"`
}

func (r Regression) String() string {
	if r.Fault != "" {
		return fmt.Sprintf("%s (%s, %s): %s", r.Task, r.Model, r.Fault, r.Detail)
	}
	return fmt.Sprintf("%s (%s): %s", r.Task, r.Model, r.Detail)
}

func Compare(baseline, current []Stat, limits Limits) []Regression {
	type key struct {
		task, model string
		fault       Fault
		mode        Mode
	}
	before := make(map[key]Stat, len(baseline))
	for _, s := range baseline {
		before[key{s.Task, s.Model, s.Fault, s.Mode}] = s
	}

	var regs []Regression
	for _, now := range current {
		was, ok := before[key{now.Task, now.Model, now.Fault, now.Mode}]
		if !ok {
			continue
		}
		if was.Rate-now.Rate > limits.MaxDrop+floatSlack {
			regs = append(regs, Regression{now.Task, now.Model, now.Fault,
				fmt.Sprintf("pass rate fell from %.0f%% to %.0f%%", was.Rate*100, now.Rate*100)})
		}
		if was.AvgCostUSD != nil && now.AvgCostUSD != nil && *was.AvgCostUSD > 0 {
			rise := *now.AvgCostUSD / *was.AvgCostUSD - 1
			if rise > limits.MaxCostRise+floatSlack {
				regs = append(regs, Regression{now.Task, now.Model, now.Fault,
					fmt.Sprintf("cost rose %.0f%% from $%.6f to $%.6f", rise*100, *was.AvgCostUSD, *now.AvgCostUSD)})
			}
		}
	}
	return regs
}

func SaveBaseline(path string, stats []Stat) error {
	data, err := json.MarshalIndent(stats, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func LoadBaseline(path string) ([]Stat, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var stats []Stat
	if err := json.Unmarshal(data, &stats); err != nil {
		return nil, fmt.Errorf("parse baseline %s: %w", path, err)
	}
	return stats, nil
}
