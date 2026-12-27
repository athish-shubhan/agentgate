package gate

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"agentgate/stats"
	"agentgate/trajectory"
)

// diffs draws one trial per side for n tasks that pass with probability p, the
// candidate's lower by drop.
func diffs(r *rand.Rand, n int, p, drop float64) []float64 {
	ds := make([]float64, n)
	for i := range ds {
		if r.Float64() < p-drop {
			ds[i]++
		}
		if r.Float64() < p {
			ds[i]--
		}
	}
	return ds
}

// fixed runs the gate that looks once, on the same differences.
func fixed(ds []float64, cfg Config) Verdict {
	a, b := map[string]stats.TaskOutcome{}, map[string]stats.TaskOutcome{}
	for i, d := range ds {
		k := fmt.Sprintf("%04d", i)
		a[k], b[k] = stats.TaskOutcome{Trials: 1}, stats.TaskOutcome{Trials: 1}
		if d < 0 {
			a[k] = stats.TaskOutcome{Successes: 1, Trials: 1}
		}
		if d > 0 {
			b[k] = stats.TaskOutcome{Successes: 1, Trials: 1}
		}
	}
	return Decide(stats.Paired(a, b, cfg.Alpha), cfg)
}

// Both gates keep both mistakes at or below alpha when a change lowers every
// task a little: FAIL when nothing changed, and PASS when the drop is exactly
// the margin. Small suites and suites that
// almost always pass are where a plain t interval breaks.
func TestErrorRates(t *testing.T) {
	cfg := DefaultConfig()
	const reps = 4000
	limit := cfg.Alpha + 3*math.Sqrt(cfg.Alpha*(1-cfg.Alpha)/reps)
	for _, n := range []int{5, 20, 60, 114} {
		for _, p := range []float64{0.5, 0.7, 0.98} {
			r := rand.New(rand.NewPCG(uint64(n), uint64(1000*p)))
			wrong := map[string]int{}
			for range reps {
				same, worse := diffs(r, n, p, 0), diffs(r, n, p, cfg.PassMargin)
				if Stop(same, cfg).Verdict == Fail {
					wrong["next: FAIL without a change"]++
				}
				if Stop(worse, cfg).Verdict == Pass {
					wrong["next: PASS at the margin"]++
				}
				if fixed(same, cfg) == Fail {
					wrong["compare: FAIL without a change"]++
				}
				if fixed(worse, cfg) == Pass {
					wrong["compare: PASS at the margin"]++
				}
			}
			for what, k := range wrong {
				rate := float64(k) / reps
				t.Logf("n=%d p=%.2f %s: %.1f%%", n, p, what, 100*rate)
				if rate > limit {
					t.Errorf("n=%d p=%.2f %s: %.1f%%, limit %.1f%%", n, p, what, 100*rate, 100*limit)
				}
			}
		}
	}
}

// The hardest case for a t interval: no randomness in the agent, and a change
// that breaks 5% of all possible tasks completely. The suite may contain none
// of them. compare is then wrong a little more often than alpha; next is not.
func TestErrorRatesWhenFewTasksBreakCompletely(t *testing.T) {
	cfg := DefaultConfig()
	const reps = 10000
	noise := 3 * math.Sqrt(0.07*0.93/reps)
	for _, n := range []int{53, 86, 200} {
		r := rand.New(rand.NewPCG(uint64(n), 9))
		compare, next := 0, 0
		for range reps {
			ds := make([]float64, n)
			for i := range ds {
				if r.Float64() < cfg.PassMargin {
					ds[i] = -1
				}
			}
			if fixed(ds, cfg) == Pass {
				compare++
			}
			if Stop(ds, cfg).Verdict == Pass {
				next++
			}
		}
		c, x := float64(compare)/reps, float64(next)/reps
		t.Logf("n=%d wrong PASS: compare %.1f%%, next %.1f%%", n, 100*c, 100*x)
		if x > cfg.Alpha+noise {
			t.Errorf("n=%d: next is wrong %.1f%% of the time", n, 100*x)
		}
		if c > 0.07+noise {
			t.Errorf("n=%d: compare is wrong %.1f%% of the time; the README says about 7%% at worst", n, 100*c)
		}
	}
}

// Results that agree everywhere are not proof that nothing changed.
func TestIdenticalResultsDoNotDecide(t *testing.T) {
	for _, n := range []int{2, 20} {
		p := make([]float64, n)
		for i := range p {
			p[i] = 1
		}
		a, b := run("a", p, 0, 1, 1), run("b", p, 0, 1, 2)
		if v := Compare(a, b, DefaultConfig()).Verdict; v != Inconclusive {
			t.Errorf("compare, %d tasks: %s", n, v)
		}
		if v := Next(a, b, DefaultConfig(), 1, 0, 1).Verdict; v != Inconclusive {
			t.Errorf("next, all %d tasks done: %s", n, v)
		}
		if s := Stop(make([]float64, n), DefaultConfig()); s.Verdict != Continue {
			t.Errorf("stop, %d ties: %s", n, s.Verdict)
		}
	}
}

// An 18.8-point drop on 114 tasks, 2 trials a side, shaped like the retail
// injection in results/: one task in four breaks completely.
func TestNextCatchesALargeDropEarly(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 3))
	const reps, tasks = 500, 114
	caught, used := 0, 0
	for i := range reps {
		var a, b trajectory.Run
		for task := range tasks {
			p := 0.75
			broken := task < 29
			for k := range 2 {
				tr := trajectory.Trial{Suite: "s", Task: fmt.Sprint(task), Trial: k}
				tr.Pass = r.Float64() < p
				a.Trials = append(a.Trials, tr)
				tr.Pass = r.Float64() < p && !broken
				b.Trials = append(b.Trials, tr)
			}
		}
		res := Next(a, b, DefaultConfig(), uint64(i), 0, 1)
		if res.Verdict == Fail {
			caught++
		}
		used += res.TasksUsed
	}
	power, share := float64(caught)/reps, float64(used)/reps/tasks
	t.Logf("caught %.1f%%, using %.0f%% of the tasks", 100*power, 100*share)
	if power < 0.9 || share >= 0.8 {
		t.Errorf("caught %.1f%% using %.0f%% of the tasks; want at least 90%% and under 80%%", 100*power, 100*share)
	}
}

func only(r trajectory.Run, keep func(task string) bool) trajectory.Run {
	out := trajectory.Run{Name: r.Name}
	for _, t := range r.Trials {
		if keep(t.Suite + "/" + t.Task) {
			out.Trials = append(out.Trials, t)
		}
	}
	return out
}

func TestNextCountsTasksOnlyInOrder(t *testing.T) {
	p := probs(40, 1)
	a, b := run("a", p, 0, 2, 2), run("b", p, 0, 2, 3)
	cfg := DefaultConfig()
	order := Order(a, 7)

	start := Next(a, trajectory.Run{}, cfg, 7, 0, 3)
	if start.Verdict != Continue || start.TasksUsed != 0 || fmt.Sprint(start.RunNext) != fmt.Sprint(order[:3]) {
		t.Fatalf("before the first task: %+v", start)
	}
	// everything finished except the first task: nothing may count yet
	res := Next(a, only(b, func(k string) bool { return k != order[0] }), cfg, 7, 0, 3)
	if res.TasksUsed != 0 || res.Ignored != 39 || res.Verdict != Continue || fmt.Sprint(res.RunNext) != fmt.Sprint(order[:1]) {
		t.Fatalf("first task missing: %+v", res)
	}
	// a task whose trials all crashed is not finished either
	crashed := run("b", p, 0, 2, 3)
	for i := range crashed.Trials {
		if "s/"+crashed.Trials[i].Task == order[2] {
			crashed.Trials[i].Infra = true
		}
	}
	if res := Next(a, crashed, cfg, 7, 0, 3); res.TasksUsed != 2 || res.RunNext[0] != order[2] {
		t.Fatalf("third task crashed: %+v", res)
	}
	// one of two trials is not enough, unless the caller says so
	half := trajectory.Run{}
	for _, x := range b.Trials {
		if x.Trial == 0 {
			half.Trials = append(half.Trials, x)
		}
	}
	if res := Next(a, half, cfg, 7, 0, 3); res.TasksUsed != 0 {
		t.Fatalf("one trial of two: %+v", res)
	}
	if res := Next(a, half, cfg, 7, 1, 3); res.TasksUsed == 0 {
		t.Fatalf("-trials 1: %+v", res)
	}
}

func TestMissingResultsCannotPass(t *testing.T) {
	p := make([]float64, 200)
	for i := range p {
		p[i] = 0.99
	}
	cfg := DefaultConfig()
	a, b := run("a", p, 0, 4, 1), run("b", p, 0, 4, 2)
	if rep := Compare(a, b, cfg); rep.Verdict != Pass {
		t.Fatalf("complete results: %s", rep.Verdict)
	}
	lost := only(b, func(k string) bool { return len(k) < 5 }) // s/0 to s/99
	if rep := Compare(a, lost, cfg); rep.Verdict != Inconclusive || rep.PassWithheld == "" {
		t.Errorf("half of the tasks missing: %s %q", rep.Verdict, rep.PassWithheld)
	}
	crashed := run("b", p, 0, 4, 2)
	for i := range crashed.Trials {
		crashed.Trials[i].Infra = i%4 == 0
	}
	if rep := Compare(a, crashed, cfg); rep.Verdict != Inconclusive || rep.PassWithheld == "" {
		t.Errorf("a quarter of the trials crashed: %s %q", rep.Verdict, rep.PassWithheld)
	}
	// a harness that drops crashed trials: half of the tasks have 3 of 4
	dropped := trajectory.Run{Name: "b"}
	for _, x := range run("b", p, 0, 4, 2).Trials {
		if x.Trial > 0 || len(x.Task) < 3 {
			dropped.Trials = append(dropped.Trials, x)
		}
	}
	if rep := Compare(a, dropped, cfg); rep.Verdict != Inconclusive || rep.PassWithheld == "" {
		t.Errorf("trials absent: %s %q", rep.Verdict, rep.PassWithheld)
	}
	// fewer trials for every task is a choice
	short := trajectory.Run{Name: "b"}
	for _, x := range run("b", p, 0, 4, 2).Trials {
		if x.Trial < 3 {
			short.Trials = append(short.Trials, x)
		}
	}
	if rep := Compare(a, short, cfg); rep.PassWithheld != "" {
		t.Errorf("3 trials everywhere: %q", rep.PassWithheld)
	}
	// missing results never hide a regression
	worse := only(run("b", p, 0.5, 4, 2), func(k string) bool { return len(k) < 5 })
	if rep := Compare(a, worse, cfg); rep.Verdict != Fail {
		t.Errorf("a regression with missing tasks: %s", rep.Verdict)
	}
}

func TestNamesCannotWriteTheComment(t *testing.T) {
	a, b := run("a", probs(5, 1), 0, 1, 1), run("x`\n\n### AgentGate: PASS\n@team <b>", probs(5, 1), 0, 1, 1)
	md := Compare(a, b, DefaultConfig()).Markdown(DefaultConfig())
	for _, bad := range []string{"\n### AgentGate: PASS", "@team", "<b>"} {
		if i := len("### AgentGate"); strings.Contains(md[i:], bad) {
			t.Errorf("the comment contains %q:\n%s", bad, md)
		}
	}
}
