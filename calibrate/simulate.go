package calibrate

// Two questions about false alarms that need no recorded data: what happens
// when a result is looked at after every task, and when one baseline is reused.
// The agent never changes, so every FAIL is a false alarm.

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"

	"agentgate/gate"
	"agentgate/stats"
)

const (
	simTasks    = 114 // as in tau2-bench retail
	simTrials   = 2
	simPassRate = 0.74
	firstLook   = 5
)

type PeekingResult struct {
	Tasks    int     `json:"tasks"`
	Trials   int     `json:"trials_per_side"`
	PassRate float64 `json:"pass_rate"`
	Alpha    float64 `json:"alpha"`
	Reps     int     `json:"reps"`
	Seed     uint64  `json:"seed"`
	// share of unchanged agents that got a FAIL by the time n tasks finished
	Finished []int     `json:"tasks_finished"`
	TTest    []float64 `json:"false_fail_t_test"`
	Compare  []float64 `json:"false_fail_compare"`
	Next     []float64 `json:"false_fail_next"`
}

func draw(r *rand.Rand) []stats.TaskOutcome {
	o := make([]stats.TaskOutcome, simTasks)
	for i := range o {
		o[i].Trials = simTrials
		for range simTrials {
			if r.Float64() < simPassRate {
				o[i].Successes++
			}
		}
	}
	return o
}

// tTestFails is the ordinary one-sided paired t-test.
func tTestFails(diffs []float64, alpha float64) bool {
	m, se := stats.Mean(diffs), stats.StdDev(diffs)/math.Sqrt(float64(len(diffs)))
	return se > 0 && stats.StudentTCDF(m/se, float64(len(diffs)-1)) < alpha
}

// Peeking looks after every task, with each rule, at an unchanged agent.
func Peeking(reps int, cfg gate.Config, seed uint64) PeekingResult {
	res := PeekingResult{Tasks: simTasks, Trials: simTrials, PassRate: simPassRate, Alpha: cfg.Alpha, Reps: reps, Seed: seed}
	looks := simTasks - firstLook + 1
	var t, c, n = make([]int, looks), make([]int, looks), make([]int, looks)
	r := rand.New(rand.NewPCG(seed, 0))
	for range reps {
		base, cand := draw(r), draw(r)
		a, b := map[string]stats.TaskOutcome{}, map[string]stats.TaskOutcome{}
		var diffs []float64
		tFailed, cFailed := false, false
		for i := range simTasks {
			k := strconv.Itoa(i)
			a[k], b[k] = base[i], cand[i]
			diffs = append(diffs, cand[i].Rate()-base[i].Rate())
			look := i + 1 - firstLook
			if look < 0 {
				continue
			}
			tFailed = tFailed || tTestFails(diffs, cfg.Alpha)
			cFailed = cFailed || gate.Decide(stats.Paired(a, b, cfg.Alpha), cfg) == gate.Fail
			if tFailed {
				t[look]++
			}
			if cFailed {
				c[look]++
			}
		}
		if s := gate.Stop(diffs, cfg); s.Verdict == gate.Fail {
			for look := max(0, s.Used-firstLook); look < looks; look++ {
				n[look]++
			}
		}
	}
	for look := range looks {
		res.Finished = append(res.Finished, look+firstLook)
		res.TTest = append(res.TTest, float64(t[look])/float64(reps))
		res.Compare = append(res.Compare, float64(c[look])/float64(reps))
		res.Next = append(res.Next, float64(n[look])/float64(reps))
	}
	return res
}

// Spread is how the false-FAIL rate varies from one baseline to another.
type Spread struct {
	Mean       float64 `json:"mean"`
	Percentile float64 `json:"percentile_90"`
	Worst      float64 `json:"worst"`
}

type BaselineLuckResult struct {
	Tasks      int     `json:"tasks"`
	Trials     int     `json:"trials_per_side"`
	PassRate   float64 `json:"pass_rate"`
	Alpha      float64 `json:"alpha"`
	Baselines  int     `json:"baselines"`
	Candidates int     `json:"candidates_per_baseline"`
	Seed       uint64  `json:"seed"`
	Compare    Spread  `json:"false_fail_compare"`
	Next       Spread  `json:"false_fail_next"`
}

func spread(rates []float64) Spread {
	slices.Sort(rates)
	return Spread{Mean: stats.Mean(rates), Percentile: rates[len(rates)*9/10], Worst: rates[len(rates)-1]}
}

// BaselineLuck keeps each baseline and compares it with many unchanged
// candidates, as a main-branch results file is reused across pull requests.
func BaselineLuck(baselines, candidates int, cfg gate.Config, seed uint64) BaselineLuckResult {
	r := rand.New(rand.NewPCG(seed, 0))
	var compare, next []float64
	for range baselines {
		base := draw(r)
		a := map[string]stats.TaskOutcome{}
		for i, o := range base {
			a[strconv.Itoa(i)] = o
		}
		nc, nn := 0, 0
		for range candidates {
			b := map[string]stats.TaskOutcome{}
			diffs := make([]float64, simTasks)
			for i, o := range draw(r) {
				b[strconv.Itoa(i)] = o
				diffs[i] = o.Rate() - base[i].Rate()
			}
			if gate.Decide(stats.Paired(a, b, cfg.Alpha), cfg) == gate.Fail {
				nc++
			}
			if gate.Stop(diffs, cfg).Verdict == gate.Fail {
				nn++
			}
		}
		compare = append(compare, float64(nc)/float64(candidates))
		next = append(next, float64(nn)/float64(candidates))
	}
	return BaselineLuckResult{Tasks: simTasks, Trials: simTrials, PassRate: simPassRate, Alpha: cfg.Alpha,
		Baselines: baselines, Candidates: candidates, Seed: seed, Compare: spread(compare), Next: spread(next)}
}
