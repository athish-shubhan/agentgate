# AgentGate

You changed a prompt, a tool or a model. Is the agent worse, or was the run unlucky? AgentGate compares two versions on the same tasks and answers **PASS**, **FAIL** or **INCONCLUSIVE**. Go, no model calls; a command line, a GitHub action and a small HTTP service.

- **`compare`** looks once, when every task is done. Its 5% error rate is approximate: at worst about 7% found, and at `-alpha 0.01` about 3%. That is for one look; asked after every task it gave 9.8% wrong FAILs in simulation, so use `next` for that.
- **`next`** may be asked after every task; it says stop, or which tasks to run next. Its 5% holds however often you ask, if the tasks are a random sample and seed, alpha, margins and counted trials stay fixed.

![false alarms when looking after every task](results/peeking.png)

## Run it

Needs Go 1.26.12 or newer.

```
go test ./... && go build -o bin/agentgate ./cmd/agentgate
bin/agentgate compare -format run -base examples/run.json -cand examples/run.json   # one task: INCONCLUSIVE
bin/agentgate compare -base main.json -cand pr.json -md comment.md                  # your own tau2-bench result files
bin/agentgate next -base main.json -cand so-far.json                                # leave out -cand to start
bin/agentgate simulate                                                              # the chart's numbers; rewrites results/
```

In a workflow: `uses: athish-shubhan/agentgate@main` with `base`, `candidate` and `format` ([inputs](action.yml)). Exit codes: 0 PASS, INCONCLUSIVE or CONTINUE; 1 FAIL; 2 bad usage or input. Impossible settings, a missing result and a trial listed twice are refused. Your own harness can write [`examples/run.json`](examples/run.json).

## Result

Resampled from published [tau2-bench](https://github.com/sierra-research/tau2-bench) trials, 2 per task and side, with regressions simulated by turning recorded passes into failures ([tables](results/SUMMARY.md), [method](docs/METHOD.md)).

| | `compare` | `next` | z-test on all trials |
|---|---|---|---|
| Wrong FAIL, same agent (mean, worst of 26 files) | 1.8%, 3.2% | 0.5%, 1.8% | 1.3%, 7.0% |
| Broken tool, 18.8 points worse: caught | 100% | 100%, after 47 of 114 tasks | 100% |
| Dropped policy line, 11.2 points | 90% | 72%, 80 tasks | 90% |
| Weaker model, 7.3 points | 55% | 30%, 102 tasks | 52% |
| Slightly worse, 1.8 points | 5% | 2% | 3% |

`next` pays off for big regressions; for small ones use `compare`. Proving "no change" is expensive: with 4 trials per task an unchanged agent gets PASS only 49% of the time.

Recorded model swaps: **5 of 9 INCONCLUSIVE**, 2 FAIL, 2 PASS. `compare`, once, on 4 trials per task: gpt-4.1-mini against gpt-4.1, claude-3.7-sonnet or o4-mini on retail, airline and telecom, from tau2-bench's published result files, not run by me; the files may differ in more than the model ([table](results/SUMMARY.md#2-real-model-swaps-full-4-trial-data)).

The first version used a plain paired t-test and said PASS when a few tasks all agreed. `compare` now adds one worst-case task to each bound; `next` replaces the t-test with a bet.

## Limits

- **I ran no agent, live or otherwise.** The agent results above are tau2-bench's recorded trials, as published or with simulated failures, except the 49%, which is simulated from pass rates estimated from them. `results/calibration.json` comes from tau2-bench commit `989d328` (`agentgate calibrate -data <results dir>`), re-run on 25 Dec 2026 with the strict loader: identical.
- **The 5% is an average over baselines.** A lucky baseline reused for every pull request can make wrong FAILs common. Simulated, with every task passing 74% of the time: one baseline in ten gives `compare` 6.5% or more wrong FAILs and `next` 3% or more; the worst of 400 gave 52% and 34% ([file](results/baseline_luck.json)). Refresh it, and give it more trials (`next` then needs `-trials`).
- **One benchmark**: customer-service tasks with a simulated user, treated as a random sample of real work.
- **Most small drops are missed**, and the trajectory rules in the comment are simple heuristics that explain a verdict without deciding it ([how well each one separates failures](results/SUMMARY.md#5-do-the-trajectory-rules-mean-anything)).
- **Not deployed.** The action has run only on the small example. The service (`agentgate serve`) has no login and binds to 127.0.0.1.

Related: Miller, "Adding Error Bars to Evals" (2024); the AgentAssay project (sequential testing of agents).
