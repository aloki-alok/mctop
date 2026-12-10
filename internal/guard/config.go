package guard

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var raw struct {
		BudgetUSD        float64            `yaml:"budget_usd"`
		Prices           map[string]float64 `yaml:"prices"`
		AllowDestructive []string           `yaml:"allow_destructive"`
		DedupeWindow     string             `yaml:"dedupe_window"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	cfg := Config{BudgetUSD: raw.BudgetUSD, Prices: raw.Prices, AllowDestructive: raw.AllowDestructive}
	if raw.DedupeWindow != "" {
		if cfg.DedupeWindow, err = time.ParseDuration(raw.DedupeWindow); err != nil || cfg.DedupeWindow <= 0 {
			return Config{}, fmt.Errorf("%s: dedupe_window takes a duration, such as 10m", path)
		}
	}
	if cfg.BudgetUSD < 0 {
		return Config{}, fmt.Errorf("%s: budget_usd cannot be negative", path)
	}
	for tool, price := range cfg.Prices {
		if price < 0 {
			return Config{}, fmt.Errorf("%s: the price of %s cannot be negative", path, tool)
		}
		if price > 0 && cfg.BudgetUSD == 0 {
			return Config{}, fmt.Errorf("%s: prices are set but budget_usd is 0, so every paid call would be refused", path)
		}
	}
	return cfg, nil
}
