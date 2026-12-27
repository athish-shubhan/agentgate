package stats

import "math"

// Bet tests whether the mean of a stream of values in [-1, 1] is at most (or
// at least) a limit, and may be checked after every value.
//
// Think of a gambler who starts with 1 and bets on every value at odds that
// are fair if the limit holds. Then the money cannot grow on average, so the
// chance that it ever reaches 1/alpha is at most alpha (Ville's inequality).
// That is true for any number of looks and any distribution, with no normal
// approximation. See Waudby-Smith and Ramdas, "Estimating means of bounded
// random variables by betting" (2024).
//
// How much to stake depends on the unknown effect, so the money is split
// evenly over several fixed stakes.
type Bet struct {
	limit   float64
	sign    float64 // +1: evidence that the mean is above limit; -1: below
	logs    [len(stakes)]float64
	maximum float64
}

var stakes = [...]float64{0.02, 0.05, 0.1, 0.2, 0.35, 0.5, 0.7, 0.9}

// Above collects evidence that the mean is greater than limit.
func Above(limit float64) *Bet { return &Bet{limit: limit, sign: 1, maximum: 1} }

// Below collects evidence that the mean is less than limit.
func Below(limit float64) *Bet { return &Bet{limit: limit, sign: -1, maximum: 1} }

// Add takes the next value, which must lie in [-1, 1].
func (b *Bet) Add(x float64) {
	gain := b.sign * (x - b.limit) / (1 + b.sign*b.limit) // never below -1
	money := 0.0
	for i, s := range stakes {
		b.logs[i] += math.Log1p(s * gain)
		money += math.Exp(b.logs[i]) / float64(len(stakes))
	}
	b.maximum = math.Max(b.maximum, money)
}

// Proves reports whether the evidence has reached level alpha at any point.
func (b *Bet) Proves(alpha float64) bool { return b.maximum >= 1/alpha }

// P is a p-value that stays valid however often it is looked at.
func (b *Bet) P() float64 { return 1 / b.maximum }
