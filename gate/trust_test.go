package gate

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"agentgate/trajectory"
)

// trials makes one trial numbered k for each of n tasks.
func trials(n, k int, pass func(task int) bool) []trajectory.Trial {
	var out []trajectory.Trial
	for _, t := range run("x", make([]float64, n), 0, 1, 1).Trials {
		t.Trial, t.Pass = k, pass(len(out))
		out = append(out, t)
	}
	return out
}

func always(int) bool { return true }

func TestNextWithholdsPassWhenTrialsCrash(t *testing.T) {
	base := trajectory.Run{Trials: trials(200, 0, always)}
	crashes := trials(200, 1, func(int) bool { return false })
	for i := range crashes {
		crashes[i].Infra = true
	}
	cand := trajectory.Run{Trials: append(trials(200, 0, always), crashes...)}
	r := Next(base, cand, DefaultConfig(), 1, 0, 1)
	if r.Verdict != Inconclusive || r.PassWithheld == "" || r.Infra == 0 || !strings.Contains(r.Text(DefaultConfig()), "no PASS") {
		t.Errorf("half of all attempts crashed: %+v", r)
	}
	worse := trajectory.Run{Trials: append(trials(200, 0, func(i int) bool { return i%2 == 0 }), crashes...)}
	if r := Next(base, worse, DefaultConfig(), 1, 0, 1); r.Verdict != Fail {
		t.Errorf("crashes must not hide a regression: %+v", r)
	}
}

// Trials added after a look must not rewrite the differences already bet on.
func TestNextIgnoresTrialsBeyondTheNeededNumber(t *testing.T) {
	base := trajectory.Run{Trials: append(trials(40, 0, always), trials(40, 1, always)...)}
	half := func(i int) bool { return i%2 == 0 }
	cand := trajectory.Run{Trials: append(trials(40, 0, half), trials(40, 1, always)...)}
	before := Next(base, cand, DefaultConfig(), 1, 0, 4)
	cand.Trials = append(cand.Trials, trials(40, 2, func(i int) bool { return !half(i) })...)
	cand.Trials = append(cand.Trials, trials(40, 3, func(int) bool { return false })...)
	if after := Next(base, cand, DefaultConfig(), 1, 0, 4); !reflect.DeepEqual(before, after) {
		t.Errorf("extra trials changed the answer:\n%+v\n%+v", before, after)
	}
}

func TestSmallestDetectableDropIncludesFailMargin(t *testing.T) {
	a, b := run("a", probs(100, 1), 0, 2, 2), run("b", probs(100, 1), 0, 2, 3)
	cfg := DefaultConfig()
	at0 := Compare(a, b, cfg).MDE
	cfg.FailMargin = 0.03
	if got := Compare(a, b, cfg).MDE; math.Abs(got-at0-0.03) > 1e-12 {
		t.Errorf("MDE %v at margin 0, %v at margin 0.03", at0, got)
	}
}

// compare's worst known case at alpha 0.01, computed exactly: it says PASS only
// if the 67 tasks contain none of the 5% that break, which happens 3.2% of the
// time. The README says "about 3%".
func TestWorstWrongPassAtOnePercent(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Alpha = 0.01
	const n = 67
	exact, term := 0.0, math.Pow(0.95, n) // P(no task breaks)
	for k := 0; k <= n; k++ {
		ds := make([]float64, n)
		for i := range k {
			ds[i] = -1
		}
		if fixed(ds, cfg) == Pass {
			exact += term
		}
		term *= float64(n-k) / float64(k+1) * 0.05 / 0.95
	}
	if math.Abs(exact-0.032) > 0.001 {
		t.Errorf("exact wrong PASS %.4f, README says about 3%%", exact)
	}
}
