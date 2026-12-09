package eval

import (
	"path/filepath"
	"strings"
	"testing"
)

func cost(v float64) *float64 { return &v }

func TestCompareFlagsPassRateDropsAndCostJumps(t *testing.T) {
	base := []Stat{
		{Task: "add", Model: "m", Rate: 1.0, AvgCostUSD: cost(0.010)},
		{Task: "echo", Model: "m", Rate: 0.8, AvgCostUSD: cost(0.010)},
		{Task: "search", Model: "m", Rate: 0.6, AvgCostUSD: cost(0.010)},
		{Task: "gone", Model: "m", Rate: 1.0},
		{Task: "fetch", Model: "m", Rate: 0.8},
	}
	cur := []Stat{
		{Task: "add", Model: "m", Rate: 0.6, AvgCostUSD: cost(0.010)},
		{Task: "echo", Model: "m", Rate: 0.8, AvgCostUSD: cost(0.020)},
		{Task: "search", Model: "m", Rate: 0.4, AvgCostUSD: cost(0.012)},
		{Task: "new", Model: "m", Rate: 0.0},
		{Task: "fetch", Model: "m", Rate: 0.6},
	}
	regs := Compare(base, cur, Limits{MaxDrop: 0.2, MaxCostRise: 0.25})
	var got []string
	for _, r := range regs {
		got = append(got, r.String())
	}
	want := []string{
		"add (m): pass rate fell from 100% to 60%",
		"echo (m): cost rose 100% from $0.010000 to $0.020000",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("regressions =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBaselineRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "baseline.json")
	stats := []Stat{{Task: "add", Model: "m", Runs: 5, Passes: 4, Rate: 0.8, AvgCostUSD: cost(0.5)}}
	if err := SaveBaseline(path, stats); err != nil {
		t.Fatal(err)
	}
	back, err := LoadBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != 1 || back[0].Rate != 0.8 || *back[0].AvgCostUSD != 0.5 {
		t.Fatalf("loaded %+v", back)
	}
}
