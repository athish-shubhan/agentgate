package calibrate

import (
	"testing"

	"agentgate/gate"
)

// The claims behind the README chart, on fewer repetitions.
func TestPeeking(t *testing.T) {
	r := Peeking(200, gate.DefaultConfig(), 3)
	last := len(r.Finished) - 1
	if r.Finished[0] != 5 || r.Finished[last] != 114 || r.TTest[last] < 0.18 || r.Next[last] > r.Alpha {
		t.Errorf("t-test %.3f, next %.3f after %d tasks", r.TTest[last], r.Next[last], r.Finished[last])
	}
	for i := 1; i <= last; i++ {
		if r.TTest[i] < r.TTest[i-1] || r.Compare[i] < r.Compare[i-1] || r.Next[i] < r.Next[i-1] {
			t.Fatalf("a FAIL so far cannot be taken back (at %d tasks)", r.Finished[i])
		}
	}
}

func TestBaselineLuck(t *testing.T) {
	r := BaselineLuck(20, 100, gate.DefaultConfig(), 4)
	if r.Compare.Mean > r.Alpha || r.Compare.Worst <= 2*r.Compare.Mean {
		t.Errorf("the rate should be low on average and high for some baselines: %+v", r.Compare)
	}
}
