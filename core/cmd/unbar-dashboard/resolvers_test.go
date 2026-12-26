package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseResolverText(t *testing.T) {
	valid, invalid := parseResolverText("1.1.1.1, 8.8.8.8:5353\n5.200.14.7/24; 2001:db8::1 [2001:db8::2]:53 1.1.1.1 nope 999.1.1.1")
	want := []string{"1.1.1.1:53", "8.8.8.8:5353", "5.200.14.0/24", "[2001:db8::1]:53", "[2001:db8::2]:53"}
	if strings.Join(valid, ",") != strings.Join(want, ",") {
		t.Fatalf("valid = %v", valid)
	}
	if len(invalid) != 2 {
		t.Fatalf("invalid = %v", invalid)
	}
	if addressCount(valid) != 260 || expandedCount([]string{"10.0.0.0/8"}) != 0 {
		t.Fatalf("counts wrong: %d", addressCount(valid))
	}
}

func TestResolverSourcePlans(t *testing.T) {
	// Built-in: Discovery seeded with the saved pool.
	cfg := Config{Resolvers: []string{"1.1.1.1:53"}}
	cfg.migrateResolvers()
	plan, err := cfg.planConnect(nil)
	if err != nil || plan.Mode != "DISCOVERY" || plan.Resolvers != "1.1.1.1:53" || plan.PoolKey != "builtin" {
		t.Fatalf("builtin plan = %+v %v", plan, err)
	}

	// Custom: only the user's list; pool seeds, rest are candidates.
	cfg.ResolverMode = "custom"
	cfg.CustomResolvers = []string{"1.1.1.1:53", "8.8.8.8:53"}
	plan, err = cfg.planConnect(nil)
	if err != nil || plan.Mode != "CUSTOM" || plan.Resolvers != "1.1.1.1:53,8.8.8.8:53" {
		t.Fatalf("custom plan = %+v %v", plan, err)
	}
	cfg.savePool(plan.PoolKey, []string{"8.8.8.8:53"})
	plan, _ = cfg.planConnect(nil)
	if plan.Resolvers != "8.8.8.8:53" || plan.User != "1.1.1.1:53" || plan.Probe != "8.8.8.8:53" {
		t.Fatalf("custom pooled plan = %+v", plan)
	}
	// Editing the list changes the pool key: old pool not reused.
	cfg.CustomResolvers = []string{"9.9.9.9:53"}
	if got := cfg.pool(nil); len(got) != 0 {
		t.Fatalf("edited list reused pool %v", got)
	}

	// Import empty and Network without DNS fail, never fall back.
	cfg.ResolverMode = "import"
	if _, err := cfg.planConnect(nil); err == nil {
		t.Fatal("empty import accepted")
	}
	cfg.ResolverMode = "network"
	if _, err := cfg.planConnect(nil); err == nil {
		t.Fatal("network without DNS accepted")
	}
	plan, err = cfg.planScan([]string{"192.168.1.1:53"})
	if err != nil || plan.Mode != "CUSTOM" || plan.Resolvers != "192.168.1.1:53" {
		t.Fatalf("network scan plan = %+v %v", plan, err)
	}
}

func TestParseResolvConf(t *testing.T) {
	got := parseResolvConf("# comment\nnameserver 192.168.1.1\nnameserver 2001:db8::53 # v6\nnameserver fe80::1\nsearch lan\nnameserver 192.168.1.1\n")
	if strings.Join(got, ",") != "192.168.1.1:53,[2001:db8::53]:53" {
		t.Fatalf("resolv.conf = %v", got)
	}
}

func TestDashboardHasResolverSources(t *testing.T) {
	for _, id := range []string{"src-builtin", "src-custom", "src-import", "src-network", "panel-custom", "panel-import", "panel-network", "importFile", "customResolvers"} {
		if !strings.Contains(string(dashboardHTML), `id="`+id+`"`) {
			t.Fatalf("dashboard missing %s", id)
		}
	}
}

func TestResolverSourceSwitchRestartsService(t *testing.T) {
	restarts := 0
	a := &App{cfgPath: t.TempDir() + "/config.json", cfg: Config{ResolverMode: "builtin"},
		client: &http.Client{Timeout: time.Second}, controlURL: "http://127.0.0.1:1",
		restartHook: func() { restarts++ }}
	post := func(body string) map[string]any {
		rec := httptest.NewRecorder()
		a.handleResolvers(rec, httptest.NewRequest(http.MethodPost, "/api/resolvers", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s: status %d body %s", body, rec.Code, rec.Body)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// Same source: no restart. Switch: restart. Saving custom list: restart.
	if out := post(`{"mode":"builtin"}`); out["restart"] != false || restarts != 0 {
		t.Fatalf("same source restarted: %v restarts=%d", out, restarts)
	}
	if out := post(`{"mode":"network"}`); out["restart"] != true || restarts != 1 {
		t.Fatalf("switch did not restart: %v restarts=%d", out, restarts)
	}
	if out := post(`{"mode":"custom","custom":"1.1.1.1"}`); out["restart"] != true || restarts != 2 {
		t.Fatalf("custom save did not restart: %v restarts=%d", out, restarts)
	}
	// Import switches source and restarts too.
	rec := httptest.NewRecorder()
	a.handleResolversImport(rec, httptest.NewRequest(http.MethodPost, "/api/resolvers/import",
		strings.NewReader(`{"name":"r.txt","text":"8.8.8.8"}`)))
	if rec.Code != 200 || restarts != 3 || a.cfg.ResolverMode != "import" {
		t.Fatalf("import: status %d restarts=%d mode=%s", rec.Code, restarts, a.cfg.ResolverMode)
	}
}

func TestDashboardPersonalization(t *testing.T) {
	html := string(dashboardHTML)
	for _, want := range []string{
		"شخصی‌سازی", "Personalization", "toggleTheme()", "theme-toggle-settings",
		"setLang('fa')", "setLang('en')", "setColour('main'", "setColour('accent'",
		"unbar-appearance", "prefers-color-scheme: dark", "html[data-theme=dark]",
		"onColour", "waitForRestart", "با تغییر منبع، سرویس خودکار راه‌اندازی مجدد می‌شود.",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("dashboard missing %q", want)
		}
	}
}
