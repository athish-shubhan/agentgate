package gate

import (
	"fmt"
	"math/rand/v2"
	"strings"

	"agentgate/stats"
	"agentgate/trajectory"
)

// Continue is Next's answer while the evidence points neither way.
const Continue Verdict = "CONTINUE"

// NextResult is the state of a gate that is still running.
type NextResult struct {
	Verdict    Verdict  `json:"verdict"`
	Seed       uint64   `json:"seed"` // of the task order; seed, alpha and margins must stay fixed
	Alpha      float64  `json:"alpha"`
	FailMargin float64  `json:"fail_margin"`
	PassMargin float64  `json:"pass_margin"`
	TasksUsed  int      `json:"tasks_used"` // tasks looked at, in order, up to the decision
	TasksTotal int      `json:"tasks_total"`
	RateA      float64  `json:"pass1_a"` // over the tasks used
	RateB      float64  `json:"pass1_b"`
	PRegress   float64  `json:"p_regression"` // evidence for FAIL; valid at every look
	PSafe      float64  `json:"p_no_large_drop"`
	RunNext    []string `json:"run_next,omitempty"` // suite/task, in the order to run them
	Waiting    string   `json:"waiting_for,omitempty"`
	Ignored    int      `json:"finished_out_of_order"` // finished, but behind a task that is not
	// Candidate trials of the tasks used that crashed, and why that stops a PASS.
	Infra        int    `json:"infra_errors"`
	PassWithheld string `json:"pass_withheld,omitempty"`
}

// Order is the order in which to run the baseline's tasks: random, so that any
// first part is a fair sample of the suite, and the same for the same seed.
func Order(a trajectory.Run, seed uint64) []string {
	oa, _ := Outcomes(a, -1)
	keys := stats.SortedKeys(oa)
	r := rand.New(rand.NewPCG(seed, 0))
	r.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	return keys
}

// Stopped is what Stop found.
type Stopped struct {
	Verdict  Verdict // PASS, FAIL or CONTINUE
	Used     int     // differences looked at
	PRegress float64
	PSafe    float64
}

// Stop goes through per-task differences (candidate minus baseline pass rate)
// in the order the tasks were run and stops at the first one that settles it.
func Stop(diffs []float64, cfg Config) Stopped {
	fail, pass := stats.Below(-cfg.FailMargin), stats.Above(-cfg.PassMargin)
	s := Stopped{Verdict: Continue}
	for _, d := range diffs {
		fail.Add(d)
		pass.Add(d)
		s.Used++
		if fail.Proves(cfg.Alpha) {
			s.Verdict = Fail
			break
		}
		if pass.Proves(cfg.Alpha) {
			s.Verdict = Pass
			break
		}
	}
	s.PRegress, s.PSafe = fail.P(), pass.P()
	return s
}

// Next looks at the candidate results so far and says whether to stop. It may
// be called after every task: the chance of a wrong FAIL, and of a wrong PASS,
// is at most cfg.Alpha each over all the looks together.
//
// trials is how many valid trials a task needs before it counts; 0 means as
// many as the baseline has. Only the first that many, by trial number, are
// used: a counted task must not change, or the bet would be rewritten. Tasks count strictly in Order. A task that has
// finished behind one that has not is ignored for now, because quick tasks are
// not a fair sample: they may be the easy ones, or the ones that crash.
func Next(a, b trajectory.Run, cfg Config, seed uint64, trials, batch int) NextResult {
	oa, _ := Outcomes(a, -1)
	byTask := b.ByTask()
	order := Order(a, seed)
	// counted is the candidate's outcome on k, and whether it has enough trials.
	counted := func(k string) (o stats.TaskOutcome, ok bool) {
		need := trials
		if need <= 0 {
			need = oa[k].Trials
		}
		for _, t := range byTask[k] {
			if o.Trials < need && !t.Infra {
				o.Trials++
				if t.Pass {
					o.Successes++
				}
			}
		}
		return o, o.Trials == need
	}
	var diffs []float64
	for _, k := range order {
		o, ok := counted(k)
		if !ok {
			break
		}
		diffs = append(diffs, o.Rate()-oa[k].Rate())
	}
	s := Stop(diffs, cfg)
	res := NextResult{Verdict: s.Verdict, Seed: seed, Alpha: cfg.Alpha, FailMargin: cfg.FailMargin, PassMargin: cfg.PassMargin,
		TasksUsed: s.Used, TasksTotal: len(order), PRegress: s.PRegress, PSafe: s.PSafe}
	total := 0
	for _, k := range order[:s.Used] {
		o, _ := counted(k)
		res.RateA += oa[k].Rate() / float64(s.Used)
		res.RateB += o.Rate() / float64(s.Used)
		for _, t := range byTask[k] {
			total++
			if t.Infra {
				res.Infra++
			}
		}
	}
	// a change that crashes the agent must not pass on the trials that survived
	if crashed := share(res.Infra, total); res.Verdict == Pass && crashed > cfg.MaxMissing {
		res.Verdict = Inconclusive
		res.PassWithheld = fmt.Sprintf("%.0f%% of the candidate's trials were infrastructure failures", 100*crashed)
	}
	if res.Verdict != Continue {
		return res
	}
	if res.TasksUsed == len(order) {
		res.Verdict = Inconclusive
		return res
	}
	for _, k := range order[res.TasksUsed:] {
		_, ok := counted(k)
		switch {
		case ok:
			res.Ignored++
		case len(res.RunNext) < batch:
			res.RunNext = append(res.RunNext, k)
		}
	}
	if res.Ignored > 0 {
		res.Waiting = order[res.TasksUsed]
	}
	return res
}

// Text is a short summary for a terminal or a CI log.
func (r NextResult) Text(cfg Config) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s after %d of %d tasks", r.Verdict, r.TasksUsed, r.TasksTotal)
	if r.TasksUsed > 0 {
		fmt.Fprintf(&b, ": pass rate %.1f%% -> %.1f%%", 100*r.RateA, 100*r.RateB)
	}
	fmt.Fprintf(&b, "\nevidence of a regression: p = %.3g; of no drop beyond %.1f points: p = %.3g (stops at %.3g; seed %d)\n", r.PRegress, 100*cfg.PassMargin, r.PSafe, cfg.Alpha, r.Seed)
	if r.PassWithheld != "" {
		fmt.Fprintf(&b, "no PASS: %s\n", r.PassWithheld)
	}
	if r.Waiting != "" {
		fmt.Fprintf(&b, "%d finished tasks are not counted yet: waiting for %s\n", r.Ignored, r.Waiting)
	}
	if len(r.RunNext) > 0 {
		b.WriteString("run next:\n")
		for _, k := range r.RunNext {
			fmt.Fprintf(&b, "  %s\n", k)
		}
	}
	return b.String()
}
