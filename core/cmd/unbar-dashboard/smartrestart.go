package main

// Smart-restart guardian (approved scenario
// unbar-dashboard-smart-restart-scenario-fa.md).
//
// It samples connection quality every 15s and runs the approved
// decision state machine. Counters, phase and phase deadline persist
// on disk before any restart, so the restart itself cannot reset the
// attempt budget or shorten warmup/assessment/wait/silence.

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	srSampleEvery    = 15 * time.Second
	srLowSamples     = 12 // 12 x 15s = 3 min sustained below threshold
	srEnterBelow     = 50.0
	srExitAtLeast    = 60.0
	srMinValid       = 5
	srMinOutcomes    = 10
	srWarmup         = 3 * time.Minute
	srAssess         = 3 * time.Minute
	srSuccessHold    = 5 * time.Minute
	srResetHold      = 30 * time.Minute
	srMaxAttempts    = 3
	srDailyCap       = 6
	srUnknownWarn    = 15 * time.Minute
	srSummaryEvery   = 5 * time.Minute
	srConnectGrace   = 3 * time.Minute
	srScanGrace      = 2 * time.Minute
	srActiveDeferMax = 10 * time.Minute
)

var (
	srWaits   = []time.Duration{10 * time.Minute, 20 * time.Minute}
	srSilence = []time.Duration{time.Hour, 2 * time.Hour, 4 * time.Hour}
)

type srState string

const (
	srNormal   srState = "normal"
	srWatching srState = "watching"
	srWarm     srState = "warmup"
	srAssessSt srState = "assessing"
	srWaiting  srState = "waiting"
	srSilent   srState = "silence"
)

type srPersist struct {
	Active       bool      `json:"active"`
	State        srState   `json:"state,omitempty"`
	PhaseUntil   int64     `json:"phaseUntilUnix,omitempty"`
	Attempts     int       `json:"attempts"`
	SilenceLevel int       `json:"silenceLevel"`
	Decisions    []int64   `json:"decisionsUnix"` // restart times, 24h window
	LastDecision string    `json:"lastDecision,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type srSample struct {
	Known          bool
	Mean           float64
	Median         float64
	Valid          int
	Healthy        int
	Connected      bool
	Established    bool
	ManualOff      bool
	Scanning       bool
	ServerSilentMs int64
	AutoSwitch     bool
	Servers        int
	UptimeMs       int64
	ActiveStreams  int
	WireBytes      uint64
}

type smartRestart struct {
	mu            sync.Mutex
	enabled       bool
	restarting    bool
	restartFn     func()
	state         srState
	lowCount      int
	phaseUntil    time.Time
	goodSince     time.Time // >=60 sustained, for reset/success
	unknownSince  time.Time
	unknownWarned bool
	lastSample    time.Time
	lastSummary   time.Time
	scanEndedAt   time.Time
	wasScanning   bool
	deferSince    time.Time
	lastWire      uint64
	lastWireAt    time.Time
	persist       srPersist
	persistPath   string
	rng           *rand.Rand
	logf          func(string)
	nowFn         func() time.Time
}

func newSmartRestart(dataDir string, logf func(string)) *smartRestart {
	s := &smartRestart{
		enabled:     true,
		state:       srNormal,
		persistPath: filepath.Join(dataDir, "smart-restart-state.json"),
		rng:         rand.New(rand.NewSource(time.Now().UnixNano())),
		logf:        logf,
		nowFn:       time.Now,
	}
	if b, err := os.ReadFile(s.persistPath); err == nil {
		var p srPersist
		if json.Unmarshal(b, &p) == nil {
			// Clamp implausible future timestamps (clock jumps).
			now := s.nowFn()
			kept := p.Decisions[:0]
			for _, d := range p.Decisions {
				if d <= now.Unix()+300 && now.Unix()-d < 86400 {
					kept = append(kept, d)
				}
			}
			p.Decisions = kept
			if p.Attempts < 0 || p.Attempts > srMaxAttempts {
				p.Attempts = 0
			}
			if p.SilenceLevel < 0 || p.SilenceLevel >= len(srSilence) {
				p.SilenceLevel = 0
			}
			if !p.Active {
				// Log-only decisions never restarted anything; do not let
				// their simulated daily cap block the first active period.
				p = srPersist{Active: true, Decisions: []int64{}}
				s.persist = p
				_ = s.save()
				s.log("active mode enabled; log-only counters reset")
			} else {
				s.persist = p
				switch p.State {
				case srWarm, srAssessSt, srWaiting, srSilent:
					s.state = p.State
					s.phaseUntil = time.Unix(p.PhaseUntil, 0)
					// Clamp implausible deadlines after clock jumps.
					if s.phaseUntil.After(now.Add(4*time.Hour + time.Minute)) {
						s.phaseUntil = now.Add(4 * time.Hour)
					}
				}
			}
		}
	}
	if !s.persist.Active {
		s.persist.Active = true
		if s.persist.Decisions == nil {
			s.persist.Decisions = []int64{}
		}
	}
	return s
}

func (s *smartRestart) save() bool {
	s.persist.Active = true
	s.persist.State = s.state
	if s.phaseUntil.IsZero() {
		s.persist.PhaseUntil = 0
	} else {
		s.persist.PhaseUntil = s.phaseUntil.Unix()
	}
	s.persist.UpdatedAt = s.nowFn()
	b, err := json.MarshalIndent(s.persist, "", "  ")
	if err != nil {
		return false
	}
	tmp := s.persistPath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		return false
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return false
	}
	if err := f.Close(); err != nil {
		return false
	}
	if err := os.Rename(tmp, s.persistPath); err != nil {
		return false
	}
	if d, err := os.Open(filepath.Dir(s.persistPath)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	// Read back before any restart is allowed.
	b2, err := os.ReadFile(s.persistPath)
	if err != nil {
		return false
	}
	var check srPersist
	return json.Unmarshal(b2, &check) == nil && check.Active &&
		check.Attempts == s.persist.Attempts && len(check.Decisions) == len(s.persist.Decisions)
}

func (s *smartRestart) log(format string, args ...any) {
	if s.logf != nil {
		s.logf("smart-restart: " + fmt.Sprintf(format, args...))
	}
}

// qualitySample derives mean/median from the status resolverMetrics.
func qualitySample(st map[string]any, cfg Config, manualOff bool) srSample {
	s := srSample{ManualOff: manualOff, AutoSwitch: cfg.AutoSwitch, Servers: len(cfg.Servers)}
	s.Connected, _ = st["connected"].(bool)
	s.Established, _ = st["established"].(bool)
	s.Scanning, _ = st["scanRunning"].(bool)
	if v, ok := st["serverSilentMs"].(float64); ok {
		s.ServerSilentMs = int64(v)
	}
	if v, ok := st["healthyResolvers"].(float64); ok {
		s.Healthy = int(v)
	}
	if v, ok := st["uptimeMs"].(float64); ok {
		s.UptimeMs = int64(v)
	}
	if v, ok := st["activeStreams"].(float64); ok {
		s.ActiveStreams = int(v)
	}
	for _, k := range []string{"wireUp", "wireDown"} {
		if v, ok := st[k].(float64); ok && v > 0 {
			s.WireBytes += uint64(v)
		}
	}
	metrics, _ := st["resolverMetrics"].([]any)
	if len(metrics) == 0 {
		return s
	}
	var sum float64
	var valid []float64
	for _, item := range metrics {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		q, ok := m["quality"].(float64)
		if !ok || math.IsNaN(q) || q < 0 || q > 100 {
			continue
		}
		sum += q
		healthy, _ := m["healthy"].(bool)
		suspended, _ := m["suspended"].(bool)
		outcomes, _ := m["outcomes"].(float64)
		if healthy && !suspended && outcomes >= srMinOutcomes {
			valid = append(valid, q)
		}
	}
	if len(valid) == 0 && sum == 0 {
		return s
	}
	s.Mean = sum / float64(len(metrics))
	s.Valid = len(valid)
	if len(valid) > 0 {
		sort.Float64s(valid)
		n := len(valid)
		if n%2 == 1 {
			s.Median = valid[n/2]
		} else {
			s.Median = (valid[n/2-1] + valid[n/2]) / 2
		}
	}
	s.Known = s.Valid >= srMinValid
	return s
}

func (s *smartRestart) guardReason(sm srSample, now time.Time) string {
	switch {
	case sm.ManualOff:
		return "manual-off"
	case !sm.Connected || !sm.Established:
		return "not-established"
	case sm.Scanning:
		return "scanning"
	case !s.scanEndedAt.IsZero() && now.Sub(s.scanEndedAt) < srScanGrace:
		return "scan-grace"
	case sm.UptimeMs > 0 && sm.UptimeMs < srConnectGrace.Milliseconds():
		return "connect-grace"
	case sm.Healthy < srMinValid:
		return "few-healthy"
	case sm.AutoSwitch && sm.Servers > 1 && sm.ServerSilentMs > 45000:
		return "server-silent-autoswitch-first"
	case !sm.Known:
		return "quality-unknown"
	}
	return ""
}

func (s *smartRestart) jitter(d time.Duration) time.Duration {
	// ±10% so retries do not phase-lock with periodic operator events.
	f := 0.9 + s.rng.Float64()*0.2
	return time.Duration(float64(d) * f)
}

func (s *smartRestart) dailyCount(now time.Time) int {
	n := 0
	for _, d := range s.persist.Decisions {
		if now.Unix()-d < 86400 {
			n++
		}
	}
	return n
}

// decide persists the attempt first, then asks the app to restart.
func (s *smartRestart) decide(sm srSample, now time.Time, trial bool) {
	if s.dailyCount(now) >= srDailyCap {
		s.state = srSilent
		s.phaseUntil = now.Add(s.jitter(srSilence[len(srSilence)-1]))
		s.log("daily cap %d reached; staying silent until %s mean=%.1f median=%.1f valid=%d",
			srDailyCap, s.phaseUntil.Format("15:04:05"), sm.Mean, sm.Median, sm.Valid)
		return
	}
	s.persist.Attempts++
	s.persist.Decisions = append(s.persist.Decisions, now.Unix())
	s.persist.LastDecision = fmt.Sprintf("restart attempt=%d trial=%v mean=%.1f median=%.1f valid=%d at=%s",
		s.persist.Attempts, trial, sm.Mean, sm.Median, sm.Valid, now.Format(time.RFC3339))
	prevState, prevPhase := s.state, s.phaseUntil
	s.state = srWarm
	s.phaseUntil = now.Add(srWarmup)
	s.lowCount = 0
	s.goodSince = time.Time{}
	s.deferSince = time.Time{}
	if !s.save() {
		// Fail-safe from the scenario: no persisted counter, no restart.
		s.log("state persist failed; NOT restarting (fail-safe) mean=%.1f median=%.1f valid=%d", sm.Mean, sm.Median, sm.Valid)
		s.persist.Attempts--
		s.persist.Decisions = s.persist.Decisions[:len(s.persist.Decisions)-1]
		_ = prevState
		_ = prevPhase
		s.state = srSilent
		s.phaseUntil = now.Add(s.jitter(srSilence[0]))
		_ = s.save()
		return
	}
	s.log("RESTART attempt=%d/%d trial=%v mean=%.1f median=%.1f valid=%d healthy=%d streams=%d",
		s.persist.Attempts, srMaxAttempts, trial, sm.Mean, sm.Median, sm.Valid, sm.Healthy, sm.ActiveStreams)
	if s.restartFn != nil && !s.restarting {
		s.restarting = true
		s.restartFn()
	}
}

func (s *smartRestart) tick(sm srSample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled || s.restarting {
		return
	}
	defer func() { _ = s.save() }()
	now := s.nowFn()
	if !s.lastSample.IsZero() && now.Sub(s.lastSample) < srSampleEvery {
		return
	}
	s.lastSample = now

	if sm.Scanning {
		s.wasScanning = true
	} else if s.wasScanning {
		s.wasScanning = false
		s.scanEndedAt = now
	}

	// Periodic distribution summary for tuning, whatever the state.
	if s.lastSummary.IsZero() || now.Sub(s.lastSummary) >= srSummaryEvery {
		s.lastSummary = now
		s.log("sample state=%s known=%v mean=%.1f median=%.1f valid=%d healthy=%d connected=%v established=%v silentMs=%d streams=%d attempts=%d daily=%d",
			s.state, sm.Known, sm.Mean, sm.Median, sm.Valid, sm.Healthy, sm.Connected, sm.Established,
			sm.ServerSilentMs, sm.ActiveStreams, s.persist.Attempts, s.dailyCount(now))
	}

	guard := s.guardReason(sm, now)
	if guard != "" {
		if guard == "quality-unknown" && sm.Connected {
			if s.unknownSince.IsZero() {
				s.unknownSince = now
			} else if now.Sub(s.unknownSince) >= srUnknownWarn && !s.unknownWarned {
				s.unknownWarned = true
				s.log("quality unknown for over %s; no decision (mean=%.1f valid=%d healthy=%d)", srUnknownWarn, sm.Mean, sm.Valid, sm.Healthy)
			}
		}
		if s.state == srWatching {
			s.state = srNormal
			s.lowCount = 0
		}
		return
	}
	s.unknownSince = time.Time{}
	s.unknownWarned = false

	low := sm.Mean < srEnterBelow && sm.Median < srEnterBelow
	good := sm.Mean >= srExitAtLeast && sm.Median >= srExitAtLeast
	if good {
		if s.goodSince.IsZero() {
			s.goodSince = now
		}
	} else {
		s.goodSince = time.Time{}
	}
	// Sustained recovery resets counters from any state.
	if good && !s.goodSince.IsZero() && now.Sub(s.goodSince) >= srResetHold &&
		(s.persist.Attempts > 0 || s.persist.SilenceLevel > 0 || s.state == srSilent) {
		s.persist.Attempts = 0
		s.persist.SilenceLevel = 0
		s.state = srNormal
		s.lowCount = 0
		s.save()
		s.log("recovered >=%.0f for %s; counters reset mean=%.1f median=%.1f", srExitAtLeast, srResetHold, sm.Mean, sm.Median)
		return
	}

	switch s.state {
	case srNormal, srWatching:
		if !low {
			if s.state == srWatching {
				s.log("watch cleared mean=%.1f median=%.1f valid=%d", sm.Mean, sm.Median, sm.Valid)
			}
			s.state = srNormal
			s.lowCount = 0
			return
		}
		s.lowCount++
		if s.state == srNormal {
			s.state = srWatching
			s.log("watching low quality mean=%.1f median=%.1f valid=%d", sm.Mean, sm.Median, sm.Valid)
		}
		if s.lowCount < srLowSamples {
			return
		}
		// Active healthy traffic: defer, bounded.
		if sm.ActiveStreams > 0 && sm.Mean >= 30 {
			if s.deferSince.IsZero() {
				s.deferSince = now
				s.lastWire, s.lastWireAt = sm.WireBytes, now
			}
			progressing := sm.WireBytes > s.lastWire
			if progressing {
				s.lastWire, s.lastWireAt = sm.WireBytes, now
			}
			if now.Sub(s.deferSince) < srActiveDeferMax && (progressing || now.Sub(s.lastWireAt) < 2*time.Minute) {
				return
			}
		}
		s.decide(sm, now, false)

	case srWarm:
		if now.Before(s.phaseUntil) {
			return
		}
		s.state = srAssessSt
		s.phaseUntil = now.Add(srAssess)
		s.lowCount = 0
		s.log("assessing after restart mean=%.1f median=%.1f valid=%d", sm.Mean, sm.Median, sm.Valid)

	case srAssessSt:
		if good && !s.goodSince.IsZero() && now.Sub(s.goodSince) >= srSuccessHold {
			s.log("attempt succeeded mean=%.1f median=%.1f; counters reset after %s healthy", sm.Mean, sm.Median, srResetHold)
			s.state = srNormal
			return
		}
		if now.Before(s.phaseUntil) {
			return
		}
		if !low {
			// Incomplete improvement: no new attempt, counters kept.
			s.log("incomplete improvement mean=%.1f median=%.1f; holding, no new attempt", sm.Mean, sm.Median)
			s.state = srNormal
			return
		}
		// Failed attempt.
		if s.persist.Attempts >= srMaxAttempts {
			d := s.jitter(srSilence[s.persist.SilenceLevel])
			s.state = srSilent
			s.phaseUntil = now.Add(d)
			s.log("attempts exhausted (%d); silence until %s mean=%.1f median=%.1f",
				s.persist.Attempts, s.phaseUntil.Format("15:04:05"), sm.Mean, sm.Median)
			s.save()
			return
		}
		wait := srWaits[min(s.persist.Attempts-1, len(srWaits)-1)]
		s.state = srWaiting
		s.phaseUntil = now.Add(s.jitter(wait))
		s.log("attempt %d failed; waiting until %s mean=%.1f median=%.1f",
			s.persist.Attempts, s.phaseUntil.Format("15:04:05"), sm.Mean, sm.Median)

	case srWaiting:
		if good {
			s.log("recovered while waiting mean=%.1f median=%.1f", sm.Mean, sm.Median)
			s.state = srNormal
			return
		}
		if now.Before(s.phaseUntil) {
			return
		}
		if low {
			s.decide(sm, now, false)
		} else {
			s.state = srNormal
			s.lowCount = 0
		}

	case srSilent:
		if good {
			s.log("recovered during silence mean=%.1f median=%.1f; silence ends early", sm.Mean, sm.Median)
			s.state = srNormal
			return
		}
		if now.Before(s.phaseUntil) {
			return
		}
		if !low {
			s.state = srNormal
			s.lowCount = 0
			return
		}
		// One trial attempt after silence; failure lengthens silence.
		s.persist.Attempts = srMaxAttempts - 1 // trial counts as the last attempt
		if s.persist.SilenceLevel < len(srSilence)-1 {
			s.persist.SilenceLevel++
		}
		s.save()
		s.decide(sm, now, true)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (s *smartRestart) setEnabled(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.enabled == enabled {
		return
	}
	s.enabled = enabled
	s.state = srNormal
	s.lowCount = 0
	s.phaseUntil = time.Time{}
	s.goodSince = time.Time{}
	s.deferSince = time.Time{}
	if !enabled {
		s.persist.Attempts = 0
		s.persist.SilenceLevel = 0
		s.persist.Decisions = []int64{}
		s.persist.LastDecision = ""
	}
	_ = s.save()
	s.log("enabled=%v", enabled)
}

// manualReset: a manual restart/connect outranks the guardian.
func (s *smartRestart) manualReset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = srNormal
	s.lowCount = 0
	s.phaseUntil = time.Time{}
	s.goodSince = time.Time{}
	s.deferSince = time.Time{}
	s.persist.Attempts = 0
	s.persist.SilenceLevel = 0
	s.persist.Decisions = []int64{}
	s.persist.LastDecision = ""
	_ = s.save()
}

// snapshot for /api/state: active mode and current decision state.
func (s *smartRestart) snapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	mode := "active"
	state := string(s.state)
	if !s.enabled {
		mode = "off"
		state = "off"
	}
	out := map[string]any{
		"mode": mode, "enabled": s.enabled, "state": state,
		"attempts": s.persist.Attempts, "silenceLevel": s.persist.SilenceLevel,
		"lastDecision": s.persist.LastDecision,
	}
	if !s.phaseUntil.IsZero() && (s.state == srWaiting || s.state == srSilent || s.state == srWarm || s.state == srAssessSt) {
		out["phaseUntilUnix"] = s.phaseUntil.Unix()
	}
	return out
}
