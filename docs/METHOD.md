# Method

## Unit: the task

Trials of one task are correlated, and both versions run the same tasks. So for each task `i` the gate takes `d_i = rate_B(i) - rate_A(i)` and works on the `d_i` alone (Miller, "Adding Error Bars to Evals", 2024).

## `compare`

A one-sided t bound at level `alpha` on each side of the mean of `d`:

- **FAIL** if the upper bound is below `-fail-margin` (default 0).
- **PASS** if the lower bound is above `-pass-margin` (default 0.05).
- **INCONCLUSIVE** otherwise.

Before each bound, one extra task is added that went as badly as possible for the claim: `d = +1` before FAIL, `-1` before PASS. Without it, tasks that all agree have zero variance and two identical results "prove" no change.

It is still a t interval. If the agent has no randomness and a change breaks 5% of tasks completely, a suite of 53 tasks misses all of them with probability 0.95^53 = 6.6% (`gate/error_test.go`).

The smallest drop reported as detectable at 80% power is `(1 + (n+1) * se * (z_{1-alpha} + z_{0.8})) / n + fail-margin`, with `se` the standard error including the extra task.

## `next`

A bet against each claim: start with 1 and stake a fraction on every `d_i`, with a gain that is never below -1. If the claim ("no regression", or "the drop is at least the margin") holds, the money cannot grow on average, so by Ville's inequality the chance that it ever reaches `1/alpha` is at most `alpha`. That covers every possible moment of looking. Eight stakes, fixed in advance, run side by side and their average counts (`stats/bet.go`).

It needs:

- **An order fixed in advance**, by the seed. A task that finishes early waits for those before it, because quick tasks are not a random sample.
- **A counted task that never changes**: only its first `-trials` valid trials, by trial number, are used. Keep `-trials` and the numbering fixed.
- **Tasks drawn at random** from the work the statement is about. It concerns the average difference, not each task.

## Missing results

Crashed trials (`infrastructure_error`, `agent_error_api`, `user_error`) are excluded from the rates. Above `-max-missing` (5%) they turn PASS into INCONCLUSIVE, in both commands; `compare` does the same for tasks or trials absent from the candidate. A FAIL still counts.

## Calibration

`agentgate calibrate` uses published tau2-bench results and fixed seeds: A/A splits of each file's 4 trials into 2 + 2, injected regressions on one side of such a split, real model swaps, and power curves from real per-task pass rates. `agentgate simulate` draws its own trials for the two false-alarm questions that need no data.

## Replay

`agentgate replay` is an HTTP proxy that records tool calls and answers them again, keyed by tool name and canonical arguments. Identical calls are served in order; use one proxy and one cassette per trial.
