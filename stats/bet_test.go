package stats

import (
	"math"
	"testing"
)

// Two values worked out by hand. With limit 0 a value of 1 multiplies the
// money on stake s by 1+s, so after n ones it is the mean of (1+s)^n.
func TestBetMoney(t *testing.T) {
	b := Above(0)
	want := 0.0
	for _, s := range stakes {
		want += math.Pow(1+s, 5) / float64(len(stakes))
	}
	for range 5 {
		b.Add(1)
	}
	if math.Abs(1/b.P()-want) > 1e-9 {
		t.Fatalf("money %v, want %v", 1/b.P(), want)
	}
	// money on record never falls, and alpha is the exact threshold
	p := b.P()
	b.Add(-1)
	if b.P() != p || !b.Proves(p) || b.Proves(p*0.999) {
		t.Fatalf("p %v then %v; Proves(p)=%v Proves(less)=%v", p, b.P(), b.Proves(p), b.Proves(p*0.999))
	}
	// at the limit the bet is fair: win and loss, weighted by their chances, give 1
	const limit = -0.05 // values -1 and 1, mean -0.05: P(1) = 0.475
	win, lose := Above(limit), Above(limit)
	win.Add(1)
	lose.Add(-1)
	money := func(b *Bet) float64 {
		m := 0.0
		for _, l := range b.logs {
			m += math.Exp(l) / float64(len(stakes))
		}
		return m
	}
	if m := 0.475*money(win) + 0.525*money(lose); math.Abs(m-1) > 1e-12 {
		t.Fatalf("expected money %v, want exactly 1", m)
	}
}
