package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func srTestGuardian(t *testing.T) (*smartRestart, *time.Time, *[]string) {
	t.Helper()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	logs := []string{}
	s := newSmartRestart(t.TempDir(), func(m string) { logs = append(logs, m) })
	s.nowFn = func() time.Time { return now }
	return s, &now, &logs
}

func srLow() srSample {
	return srSample{Known: true, Mean: 40, Median: 42, Valid: 10, Healthy: 12,
		Connected: true, Established: true, UptimeMs: 600000}
}
func srGood() srSample {
	s := srLow()
	s.Mean, s.Median = 80, 82
	return s
}

func TestSmartRestartActiveDecisionAfterSustainedLow(t *testing.T) {
	s, now, logs := srTestGuardian(t)
	restarts := 0
	s.restartFn = func() { restarts++ }
	for i := 0; i < srLowSamples; i++ {
		s.tick(srLow())
		*now = now.Add(srSampleEvery)
	}
	joined := strings.Join(*logs, "\n")
	if !strings.Contains(joined, "RESTART attempt=1/3") || restarts != 1 {
		t.Fatalf("no active restart decision restarts=%d:\n%s", restarts, joined)
	}
	// A fresh process must resume warmup, not restart again early.
	s2 := newSmartRestart(filepath.Dir(s.persistPath), func(string) {})
	s2.nowFn = func() time.Time { return *now }
	restarts2 := 0
	s2.restartFn = func() { restarts2++ }
	if s2.state != srWarm || s2.persist.Attempts != 1 {
		t.Fatalf("restored state=%s attempts=%d", s2.state, s2.persist.Attempts)
	}
	for i := 0; i < srLowSamples+2; i++ {
		s2.tick(srLow())
		*now = now.Add(srSampleEvery)
	}
	if restarts2 != 0 {
		t.Fatal("restarted again during restored warmup")
	}
	if s.persist.Attempts != 1 {
		t.Fatalf("attempts=%d", s.persist.Attempts)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(s.persistPath), "smart-restart-state.json")); err != nil {
		t.Fatal("state not persisted", err)
	}
}

func TestSmartRestartShortDipAndGuardsDoNothing(t *testing.T) {
	s, now, logs := srTestGuardian(t)
	for i := 0; i < srLowSamples-1; i++ {
		s.tick(srLow())
		*now = now.Add(srSampleEvery)
	}
	s.tick(srGood())
	manual := srLow()
	manual.ManualOff = true
	for i := 0; i < srLowSamples+2; i++ {
		*now = now.Add(srSampleEvery)
		s.tick(manual)
	}
	if strings.Contains(strings.Join(*logs, "\n"), "RESTART attempt") {
		t.Fatal("decision on short dip or manual-off")
	}
}

func TestSmartRestartExhaustionGoesSilent(t *testing.T) {
	s, now, logs := srTestGuardian(t)
	s.restartFn = func() { s.restarting = false } // simulate new process
	// Drive 3 failed attempts through warmup/assess/wait phases.
	for attempt := 0; attempt < 3; attempt++ {
		if attempt == 0 {
			for i := 0; i < srLowSamples; i++ {
				s.tick(srLow())
				*now = now.Add(srSampleEvery)
			}
		}
		*now = now.Add(srWarmup + time.Second)
		s.tick(srLow()) // -> assessing
		*now = now.Add(srAssess + time.Second)
		s.tick(srLow()) // fail -> waiting or silence
		*now = now.Add(30 * time.Minute)
		s.tick(srLow()) // waiting -> next decide
	}
	if s.state != srSilent {
		t.Fatalf("state=%s logs=%v", s.state, *logs)
	}
	if !strings.Contains(strings.Join(*logs, "\n"), "attempts exhausted") {
		t.Fatalf("no exhaustion log: %v", *logs)
	}
}

func TestQualitySampleMeanMedian(t *testing.T) {
	metrics := []any{}
	for _, q := range []float64{90, 80, 40, 30, 20, 10} {
		metrics = append(metrics, map[string]any{
			"quality": q, "healthy": true, "suspended": false, "outcomes": float64(20)})
	}
	st := map[string]any{"connected": true, "established": true,
		"healthyResolvers": float64(6), "resolverMetrics": metrics}
	sm := qualitySample(st, Config{}, false)
	if !sm.Known || sm.Valid != 6 || sm.Median != 35 {
		t.Fatalf("sample=%+v", sm)
	}
}

func TestSmartRestartLogOnlyStateMigrationResetsCounters(t *testing.T) {
	dir := t.TempDir()
	old := map[string]any{"attempts": 2, "silenceLevel": 2,
		"decisionsUnix": []int64{1, 2, 3, 4, 5, 6}, "lastDecision": "would-restart"}
	b, _ := json.Marshal(old)
	if err := os.WriteFile(filepath.Join(dir, "smart-restart-state.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	s := newSmartRestart(dir, func(string) {})
	if s.persist.Attempts != 0 || len(s.persist.Decisions) != 0 || !s.persist.Active {
		t.Fatalf("migration did not reset: %+v", s.persist)
	}
}

func TestSmartRestartDisabledNeverRestarts(t *testing.T) {
	s, now, _ := srTestGuardian(t)
	restarts := 0
	s.restartFn = func() { restarts++ }
	s.setEnabled(false)
	for i := 0; i < srLowSamples+2; i++ {
		s.tick(srLow())
		*now = now.Add(srSampleEvery)
	}
	if restarts != 0 || s.snapshot()["mode"] != "off" {
		t.Fatalf("disabled guardian restarted or snapshot wrong: %v", s.snapshot())
	}
}
