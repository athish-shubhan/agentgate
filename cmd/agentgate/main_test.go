package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"agentgate/gate"
	"agentgate/trajectory"
)

// writeRun writes a run in agentgate JSON format where task i passes
// round(rates[i]*n) of n trials.
func writeRun(t *testing.T, dir, name string, rates []float64, n int) string {
	t.Helper()
	r := trajectory.Run{Name: name}
	for i, p := range rates {
		for k := 0; k < n; k++ {
			r.Trials = append(r.Trials, trajectory.Trial{Suite: "s", Task: fmt.Sprint(i), Trial: k, Pass: float64(k) < p*float64(n)})
		}
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".json")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func flat(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func runCLI(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestCompareExitCodes(t *testing.T) {
	dir := t.TempDir()
	base := writeRun(t, dir, "base", flat(0.75, 60), 4)
	bad := writeRun(t, dir, "bad", flat(0.25, 60), 4)
	same := writeRun(t, dir, "same", flat(0.75, 60), 4)

	if code, out, _ := runCLI("compare", "-format", "run", "-base", base, "-cand", bad); code != exitFail || !strings.Contains(out, "FAIL") {
		t.Fatalf("regression: exit %d\n%s", code, out)
	}
	if code, out, _ := runCLI("compare", "-format", "run", "-base", base, "-cand", same); code != exitOK || !strings.Contains(out, "PASS") {
		t.Fatalf("no change: exit %d\n%s", code, out)
	}
}

// Input problems must exit 2, never 1, so CI does not report them as a
// regression of the agent.
func TestCompareInputErrorsExit2(t *testing.T) {
	dir := t.TempDir()
	base := writeRun(t, dir, "base", flat(0.75, 10), 2)
	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, []byte(`{"name":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing file", []string{"-format", "run", "-base", base, "-cand", filepath.Join(dir, "nope.json")}, "no such file"},
		{"missing flag", []string{"-format", "run", "-base", base}, "-base and -cand are required"},
		{"bad format", []string{"-format", "runn", "-base", base, "-cand", base}, `unknown -format "runn"`},
		{"no trials", []string{"-format", "run", "-base", base, "-cand", empty}, "no trials"},
		{"tau2 file with -format run", []string{"-format", "run", "-base", base, "-cand", "../../README.md"}, "README.md"},
		{"bad alpha", []string{"-format", "run", "-base", base, "-cand", base, "-alpha", "0.7"}, "alpha"},
		{"margins", []string{"-format", "run", "-base", base, "-cand", base, "-pass-margin", "0", "-fail-margin", "0.1"}, "pass-margin"},
		{"unwritable md", []string{"-format", "run", "-base", base, "-cand", base, "-md", filepath.Join(dir, "no", "dir", "c.md")}, "no such file"},
		{"unknown flag", []string{"-bogus"}, "bogus"},
	}
	for _, c := range cases {
		code, _, stderr := runCLI(append([]string{"compare"}, c.args...)...)
		if code != exitError || !strings.Contains(stderr, c.want) {
			t.Errorf("%s: exit %d, stderr %q (want exit 2 containing %q)", c.name, code, stderr, c.want)
		}
	}
	if code, _, _ := runCLI("nope"); code != exitError {
		t.Errorf("unknown command: exit %d", code)
	}
	if code, _, _ := runCLI(); code != exitError {
		t.Errorf("no command: exit %d", code)
	}
}

// With 1 trial per task pass^2..pass^4 are undefined (NaN), which
// encoding/json rejects.
func TestCompareJSONReportWithUndefinedPassK(t *testing.T) {
	dir := t.TempDir()
	base := writeRun(t, dir, "base", flat(1, 5), 1)
	cand := writeRun(t, dir, "cand", flat(1, 5), 1)
	js, md := filepath.Join(dir, "r.json"), filepath.Join(dir, "c.md")
	code, out, stderr := runCLI("compare", "-format", "run", "-base", base, "-cand", cand, "-json", js, "-md", md)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	b, err := os.ReadFile(js)
	if err != nil {
		t.Fatal(err)
	}
	var rep gate.Report
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatalf("report is not valid JSON (%v): %q", err, b)
	}
	if rep.Overall.Tasks != 5 || len(rep.PassKA) != 4 || rep.PassKA[0] != 1 || !strings.Contains(string(b), "null") {
		t.Fatalf("report: %s", b)
	}
	comment, _ := os.ReadFile(md)
	if string(comment) != out || !strings.Contains(out, "n/a") {
		t.Fatalf("comment file differs from stdout or lacks n/a:\n%s", comment)
	}
}

func TestCompareExampleRun(t *testing.T) {
	code, out, stderr := runCLI("compare", "-format", "run", "-base", "../../examples/run.json", "-cand", "../../examples/run.json")
	if code != exitOK || !strings.Contains(out, "INCONCLUSIVE") || !strings.Contains(out, "fewer than 2 shared tasks") {
		t.Fatalf("exit %d %s\n%s", code, stderr, out)
	}
}

// A typo in -mode used to select Record (the zero Mode) silently, which
// overwrites the cassette on exit.
func TestReplayRejectsUnknownMode(t *testing.T) {
	err := cmdReplay([]string{"-mode", "replay-only", "-cassette", filepath.Join(t.TempDir(), "c.jsonl")})
	if err == nil || !strings.Contains(err.Error(), `unknown -mode "replay-only"`) {
		t.Fatalf("got %v", err)
	}
	err = cmdReplay([]string{"-mode", "record"})
	if err == nil || !strings.Contains(err.Error(), "needs -upstream") {
		t.Fatalf("record without upstream: %v", err)
	}
}

// A typical eval: run what next asks for, ask again, stop when it says so.
func TestNextDrivesAnEval(t *testing.T) {
	dir := t.TempDir()
	base := writeRun(t, dir, "base", flat(1, 60), 1)
	broken := writeRun(t, dir, "broken", append(flat(0, 30), flat(1, 30)...), 1)
	all, err := load(broken, "run")
	if err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(dir, "partial.json")
	var done trajectory.Run
	args := []string{"next", "-format", "run", "-base", base, "-batch", "4", "-json"}
	for calls := 1; ; calls++ {
		code, out, stderr := runCLI(args...)
		var res gate.NextResult
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("exit %d, %v: %s", code, err, stderr)
		}
		if res.Verdict == gate.Fail {
			if code != exitFail || res.TasksUsed > 40 || calls < 2 {
				t.Fatalf("exit %d after %d calls: %+v", code, calls, res)
			}
			break
		}
		if res.Verdict != gate.Continue || code != exitOK || len(res.RunNext) == 0 {
			t.Fatalf("exit %d: %+v", code, res)
		}
		for _, want := range res.RunNext {
			for _, tr := range all.Trials {
				if tr.Suite+"/"+tr.Task == want {
					done.Trials = append(done.Trials, tr)
				}
			}
		}
		b, _ := json.Marshal(done)
		if err := os.WriteFile(partial, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if calls == 1 {
			args = append(args, "-cand", partial)
		}
	}
	if code, _, stderr := runCLI("next", "-format", "run", "-cand", partial); code != exitError || !strings.Contains(stderr, "-base is required") {
		t.Fatalf("no base: exit %d %s", code, stderr)
	}
}

// Every mode used to go on with an empty cassette when the file could not be
// read, and then overwrote it on exit.
func TestReplayDoesNotReplaceAnUnreadableCassette(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.jsonl")
	if err := os.WriteFile(path, []byte("{broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"record", "replay", "replay-or-record"} {
		err := cmdReplay([]string{"-mode", mode, "-cassette", path, "-upstream", "http://127.0.0.1:1", "-addr", "127.0.0.1:0"})
		if err == nil || !strings.Contains(err.Error(), "c.jsonl:1") {
			t.Errorf("%s: got %v", mode, err)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != "{broken\n" {
		t.Fatalf("cassette is now %q", b)
	}
}

// Ctrl-C and SIGTERM (what CI sends) must leave the recording on disk.
func TestReplaySavesOnSIGTERM(t *testing.T) {
	ignored := make(chan os.Signal, 1)
	signal.Notify(ignored, syscall.SIGTERM) // the test itself must survive it
	defer signal.Stop(ignored)
	tool := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "42") }))
	defer tool.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	path := filepath.Join(t.TempDir(), "c.jsonl")
	ended := make(chan error, 1)
	go func() {
		ended <- cmdReplay([]string{"-mode", "record", "-cassette", path, "-upstream", tool.URL, "-addr", addr})
	}()
	var resp *http.Response
	for range 100 {
		if resp, err = http.Post("http://"+addr+"/tools/price", "application/json", strings.NewReader(`{"sku":1}`)); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("still running after SIGTERM")
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), "price") {
		t.Fatalf("cassette %q, %v", b, err)
	}
}

// Values that would switch the gate off used to be accepted with exit 0.
func TestImpossibleSettingsExit2(t *testing.T) {
	base := writeRun(t, t.TempDir(), "base", flat(0.75, 10), 2)
	both := []string{"-alpha NaN", "-fail-margin NaN", "-pass-margin NaN", "-max-missing NaN", "-max-missing 1",
		"-pass-margin 5", "-fail-margin -0.1"}
	for command, bad := range map[string][]string{"compare": both, "next": append(both, "-trials -1")} {
		for _, flags := range bad {
			args := append([]string{command, "-format", "run", "-base", base, "-cand", base}, strings.Fields(flags)...)
			if code, _, stderr := runCLI(args...); code != exitError || !strings.Contains(stderr, "need ") {
				t.Errorf("%s %s: exit %d, stderr %q", command, flags, code, stderr)
			}
		}
	}
}

func TestNextPrintsItsSeed(t *testing.T) {
	base := writeRun(t, t.TempDir(), "base", flat(0.75, 10), 2)
	_, out, stderr := runCLI("next", "-format", "run", "-base", base, "-seed", "7", "-json")
	if !strings.Contains(out, `"seed": 7`) {
		t.Errorf("no seed in %s %s", out, stderr)
	}
	if _, out, _ := runCLI("next", "-format", "run", "-base", base, "-seed", "7"); !strings.Contains(out, "seed 7") {
		t.Errorf("no seed in %s", out)
	}
}

// Replay serves the oldest answer first, so recording again must not append.
func TestRecordRefusesAnExistingCassette(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.jsonl")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		ended <- cmdReplay([]string{"-mode", "record", "-cassette", path, "-upstream", "http://127.0.0.1:1", "-addr", "127.0.0.1:0"})
	}()
	select {
	case err := <-ended:
		if err == nil || !strings.Contains(err.Error(), "exists") {
			t.Fatalf("got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("record started on an existing cassette")
	}
}
