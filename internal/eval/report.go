package eval

import "math"

type Stat struct {
	Task   string  `json:"task"`
	Model  string  `json:"model"`
	Fault  Fault   `json:"fault,omitempty"`
	Mode   Mode    `json:"mode,omitempty"`
	Runs   int     `json:"runs"`
	Passes int     `json:"passes"`
	Rate   float64 `json:"pass_rate"`
	Low    float64 `json:"pass_rate_low"`
	High   float64 `json:"pass_rate_high"`

	AvgInputTokens  float64  `json:"avg_input_tokens"`
	AvgOutputTokens float64  `json:"avg_output_tokens"`
	AvgSeconds      float64  `json:"avg_seconds"`
	AvgCostUSD      *float64 `json:"avg_cost_usd,omitempty"`
	DuplicateWrites int      `json:"runs_that_wrote_twice,omitempty"`
	AvgPolls        float64  `json:"avg_polls"`
}

type Price struct {
	Input  float64 `yaml:"input" json:"input"`
	Output float64 `yaml:"output" json:"output"`
}

const tokensPerPriceUnit = 1_000_000

type Report struct {
	Stats []Stat `json:"stats"`
	Runs  []Run  `json:"runs"`
}

func Summarize(runs []Run, prices map[string]Price) Report {
	type key struct {
		task, model string
		fault       Fault
		mode        Mode
	}
	index := map[key]int{}
	var stats []Stat
	for _, r := range runs {
		k := key{r.Task, r.Model, r.Fault, r.Mode}
		i, ok := index[k]
		if !ok {
			i = len(stats)
			index[k] = i
			stats = append(stats, Stat{Task: r.Task, Model: r.Model, Fault: r.Fault, Mode: r.Mode})
		}
		stats[i].Runs++
		stats[i].AvgInputTokens += float64(r.Usage.InputTokens)
		stats[i].AvgOutputTokens += float64(r.Usage.OutputTokens)
		stats[i].AvgSeconds += r.Duration.Seconds()
		stats[i].AvgPolls += float64(r.Polls)
		if r.Pass {
			stats[i].Passes++
		}
		if r.DuplicateWrites > 0 {
			stats[i].DuplicateWrites++
		}
	}
	for i := range stats {
		s := &stats[i]
		s.Rate = float64(s.Passes) / float64(s.Runs)
		s.Low, s.High = Wilson(s.Passes, s.Runs)
		n := float64(s.Runs)
		s.AvgInputTokens /= n
		s.AvgOutputTokens /= n
		s.AvgSeconds /= n
		s.AvgPolls /= n
		if p, ok := prices[s.Model]; ok {
			cost := (s.AvgInputTokens*p.Input + s.AvgOutputTokens*p.Output) / tokensPerPriceUnit
			s.AvgCostUSD = &cost
		}
	}
	return Report{Stats: stats, Runs: runs}
}

const z95 = 1.959964

func Wilson(passes, runs int) (low, high float64) {
	if runs == 0 {
		return 0, 0
	}
	n := float64(runs)
	p := float64(passes) / n
	denom := 1 + z95*z95/n
	center := (p + z95*z95/(2*n)) / denom
	margin := z95 * math.Sqrt(p*(1-p)/n+z95*z95/(4*n*n)) / denom
	return math.Max(0, center-margin), math.Min(1, center+margin)
}
