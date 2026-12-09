package eval

import "math"

type Stat struct {
	Task   string  `json:"task"`
	Model  string  `json:"model"`
	Runs   int     `json:"runs"`
	Passes int     `json:"passes"`
	Rate   float64 `json:"pass_rate"`
	Low    float64 `json:"pass_rate_low"`
	High   float64 `json:"pass_rate_high"`
}

type Report struct {
	Stats []Stat `json:"stats"`
	Runs  []Run  `json:"runs"`
}

func Summarize(runs []Run) Report {
	type key struct{ task, model string }
	index := map[key]int{}
	var stats []Stat
	for _, r := range runs {
		k := key{r.Task, r.Model}
		i, ok := index[k]
		if !ok {
			i = len(stats)
			index[k] = i
			stats = append(stats, Stat{Task: r.Task, Model: r.Model})
		}
		stats[i].Runs++
		if r.Pass {
			stats[i].Passes++
		}
	}
	for i := range stats {
		s := &stats[i]
		s.Rate = float64(s.Passes) / float64(s.Runs)
		s.Low, s.High = wilson(s.Passes, s.Runs)
	}
	return Report{Stats: stats, Runs: runs}
}

const z95 = 1.959964

func wilson(passes, runs int) (low, high float64) {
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
