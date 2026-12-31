package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	h := hashPassword("correct horse")
	if !verifyPassword("correct horse", h) || verifyPassword("wrong", h) {
		t.Fatal("password verification failed")
	}
}

func TestParseSubscriptionBody(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	otherKeyBytes := make([]byte, 32)
	otherKeyBytes[0] = 1
	otherKey := base64.StdEncoding.EncodeToString(otherKeyBytes)
	payload, _ := json.Marshal(map[string]string{"name": "Linked", "zone": "r2.example.com", "pubkey": otherKey, "country": "DE"})
	link := "unbar://" + base64.RawURLEncoding.EncodeToString(payload)

	tests := map[string]string{
		"json array":         `[{"name":"One","zone":"r.example.com","pubkey":"` + key + `","country":"DE"},{"bad":true}]`,
		"single object":      `{"name":"One","zone":"r.example.com","pubkey":"` + key + `"}`,
		"array of links":     `["` + link + `"]`,
		"links with comment": "# subscription\n" + link + "\n",
		"wrapper":            `{"servers":[{"name":"One","zone":"r.example.com","pubkey":"` + key + `"}]}`,
	}
	for name, body := range tests {
		servers := parseSubscriptionBody([]byte(body))
		if len(servers) != 1 || servers[0].Source != "subscription" || servers[0].Zone == "" {
			t.Fatalf("%s: got %+v", name, servers)
		}
	}
	if servers := parseSubscriptionBody([]byte(`[{"bad":true}]`)); len(servers) != 0 {
		t.Fatalf("invalid subscription accepted: %+v", servers)
	}
}

func TestParseUnbarLink(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	payload, _ := json.Marshal(map[string]string{"name": "Test", "zone": "r.example.com", "pubkey": key, "country": "IR"})
	link := "unbar://" + base64.RawURLEncoding.EncodeToString(payload)
	s, err := parseServerInput(link)
	if err != nil || s.Name != "Test" || s.Zone != "r.example.com" {
		t.Fatalf("parse failed: %+v %v", s, err)
	}
}

func TestTCPModeMappingAndPersistence(t *testing.T) {
	if tcpModeValue(false) != "auto" || scanTransport(false) != "udp" {
		t.Fatal("UDP mode mapping wrong")
	}
	if tcpModeValue(true) != "on" || scanTransport(true) != "udptcp" {
		t.Fatal("UDP+TCP mode mapping wrong")
	}
	raw, _ := json.Marshal(Config{TCPMode: true})
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil || !cfg.TCPMode {
		t.Fatalf("tcpMode not persisted: %s %v", raw, err)
	}
}

func TestSocksCredentialsPersistAndDashboardFields(t *testing.T) {
	raw, _ := json.Marshal(Config{SocksUser: "u1", SocksPass: "p1"})
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil || cfg.SocksUser != "u1" || cfg.SocksPass != "p1" {
		t.Fatalf("socks credentials not persisted: %s %v", raw, err)
	}
	html := string(dashboardHTML)
	for _, want := range []string{`id="socksUser"`, `id="socksPass"`, "socksUser:$('socksUser').value.trim()", "function smoothMetrics(", "function bubbleColour(", `id="homeSocksUser"`, `id="homeSocksPass"`, "function toggleHomePass(", "togglePass('socksPass',this)", `class="compactfields"`, `data-fa="هر دو خالی یعنی بدون رمز."`} {
		if !strings.Contains(html, want) {
			t.Fatalf("dashboard missing %q", want)
		}
	}
	if strings.Contains(html, "outbound ساکسِ 3x-ui") || strings.Contains(html, "3x-ui SOCKS outbound") {
		t.Fatal("3x-ui text remains in SOCKS username/password section")
	}
}

func TestCheckboxOptionsAreSwitches(t *testing.T) {
	html := string(dashboardHTML)
	if got := strings.Count(html, `type="checkbox"`); got != 6 {
		t.Fatalf("expected 6 switch options, got %d", got)
	}
	for _, want := range []string{
		".switch input{appearance:none",
		"width:40px;height:24px",
		".switch input::after{",
		"width:18px;height:18px",
		"background:#fff",
		".switch input:checked{background:var(--blue)",
		".switch input:checked::after{inset-inline-start:20px}",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("switch styling missing %q", want)
		}
	}
	if strings.Contains(html, "transform:scale(1.35)") || strings.Contains(html, "transform:scale(1.45)") {
		t.Fatal("old scaled checkbox styling remains")
	}
}

func TestLiveResolversSortableLikeHome(t *testing.T) {
	for _, key := range []string{"rank", "addr", "transport", "quality", "effectiveRttMs", "loss", "answerLimit", "carriedBytes", "dataShare", "outcomes"} {
		if !strings.Contains(string(dashboardHTML), "sortLiveMetrics('"+key+"')") || !strings.Contains(string(dashboardHTML), `data-live-arrow="`+key+`"`) {
			t.Fatalf("live resolvers missing sortable %s column", key)
		}
	}
}

func TestBubbleChartDomainAndFrame(t *testing.T) {
	html := string(dashboardHTML)
	// Default domain is exactly 512..1232 B and 0..100%; axes and bubble
	// size are customizable from every numeric table metric and persisted.
	for _, want := range []string{
		"{x0:512,x1:1232,y0:0,y1:100}",
		"answerLimit:{",
		"domain:()=>[512,1232]",
		"quality:{",
		"domain:()=>[0,100]",
		"effectiveRttMs:{",
		"loss:{",
		"carriedBytes:{",
		"dataShare:{",
		"outcomes:{",
		"rank:{",
		`id="chartX"`,
		`id="chartY"`,
		`id="chartSize"`,
		"setChartMetric('x',this.value)",
		"setChartMetric('y',this.value)",
		"setChartMetric('size',this.value)",
		"unbar-chart-v3",
		// Inset mapping plus radius clamp keeps edge bubbles inside the frame.
		"pad=34",
		"cx=Math.min(Math.max(cx,L+r+2),W-R-r-2)",
		"cy=Math.min(Math.max(cy,Tp+r+2),H-B-r-2)",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("bubble chart missing %q", want)
		}
	}
}

func TestTopControlsAndSettingsOrder(t *testing.T) {
	html := string(dashboardHTML)
	// Top panel carries the logo plus FA/EN and a light/dark icon.
	// Login card keeps a centered logo and the same FA/EN + theme controls.
	for _, want := range []string{
		`class="lang-fa-btn" onclick="setLang('fa')">فا<`,
		`class="lang-en-btn" onclick="setLang('en')">EN<`,
		`class="theme-toggle-btn" onclick="toggleTheme()"`,
		`function toggleTheme()`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("top controls missing %q", want)
		}
	}
	if strings.Count(html, `class="theme-toggle-btn" onclick="toggleTheme()"`) != 3 {
		t.Fatal("single theme toggle must exist in login card, sidebar and mobile topbar")
	}
	if strings.Contains(html, "themeseg") || strings.Contains(html, "setTheme(") {
		t.Fatal("theme control must be a single toggle, not a two-button segment")
	}
	if strings.Count(html, `class="topcontrols"`) != 3 {
		t.Fatal("top controls must exist in login card, sidebar and mobile topbar")
	}
	if !strings.Contains(html, ".login .logo{display:flex;justify-content:center}") {
		t.Fatal("login logo must be centered")
	}
	if strings.Contains(html, `id="langBtn"`) || strings.Contains(html, `id="langBtnM"`) {
		t.Fatal("old language buttons remain")
	}
	// Settings order: auto-connect, ports/access, personalization,
	// service, backup. Logs are their own tab.
	order := []string{`id="autoConnect"`, "پورت و دسترسی داشبورد", `data-fa="شخصی‌سازی"`, `data-fa="سرویس"`, `data-fa="پشتیبان"`}
	last := -1
	for _, want := range order {
		idx := strings.Index(html, want)
		if idx < 0 || idx < last {
			t.Fatalf("settings order broken at %q", want)
		}
		last = idx
	}
	// Fastest/Auto switch live in Servers, logo is back on top of the menu,
	// System theme is gone, logs are a separate tab with copy/download,
	// and language/theme/transport controls are compact.
	servers := strings.Index(html, `id="tab-servers"`)
	settings := strings.Index(html, `id="tab-settings"`)
	if f := strings.Index(html, `id="fastest"`); f < servers || f > settings {
		t.Fatal("fastest switch must be in Servers")
	}
	if a := strings.Index(html, `id="autoSwitch"`); a < servers || a > settings {
		t.Fatal("auto switch must be in Servers")
	}
	for _, want := range []string{
		`<aside><div class="logo"><img class="theme-logo" src="/assets/logo-light.png"`,
		`<div class="topbar"><div class="logo">`,
		`id="tab-logs"`, "function copyLogs()", "function downloadLogs()",
		"navigator.clipboard.writeText", ".txt`",
		"segmented compact",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("dashboard missing %q", want)
		}
	}
	if strings.Contains(html, "setTheme('system')") || strings.Contains(html, `id="theme-system"`) {
		t.Fatal("system theme must be removed")
	}
	if strings.Count(html, "segmented compact") != 3 {
		t.Fatal("language, theme and transport controls must be compact")
	}
}

func TestGuideTabComplete(t *testing.T) {
	html := string(dashboardHTML)
	for _, want := range []string{
		`id="tab-guide"`, "guide:'راهنما'", "guide:'Guide'",
		"'home','resolvers','servers','settings','logs','guide'",
		"اتصال و ساکس محلی", "نمودار و جدول ریزالورها", "منبع و اسکن ریزالورها",
		"سرورها و اشتراک", "تنظیمات اتصال", "پورت، دامنه و رمز داشبورد",
		"شخصی‌سازی", "پشتیبان، لاگ و رفع اشکال",
		"Connection and local SOCKS", "Backup, logs and troubleshooting",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("guide missing %q", want)
		}
	}
	if strings.Count(html, "<details") < 8 {
		t.Fatal("guide sections missing")
	}
}

func TestTopVerifiedResolversUsesAddrAndCaps24(t *testing.T) {
	verified := make([]any, 0, 30)
	for i := 0; i < 30; i++ {
		verified = append(verified, map[string]any{"addr": "192.0.2." + string(rune('a'+i)) + ":53"})
	}
	got := topVerifiedResolvers(verified)
	if len(got) != 24 || got[0] != "192.0.2.a:53" {
		t.Fatalf("top verified = %v", got)
	}
}

func TestSessionsPersistAcrossRestartAndSlide(t *testing.T) {
	dir := t.TempDir()
	a := &App{dataDir: dir, sessions: map[string]time.Time{}}
	// Session close to expiry: auth must renew it (sliding), not kick out.
	a.sessions[sessionKey("abc")] = time.Now().Add(time.Hour)
	a.sessions[sessionKey("expired")] = time.Now().Add(-time.Hour)
	a.mu.Lock()
	a.saveSessionsLocked()
	a.mu.Unlock()
	if info, err := os.Stat(filepath.Join(dir, "sessions.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("sessions file: %v %v", info, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "sessions.json")); strings.Contains(string(raw), `"abc"`) {
		t.Fatal("raw session id stored")
	}
	// Simulated restart: a fresh App loads the same sessions, expired pruned.
	b := &App{dataDir: dir, sessions: loadSessions(dir)}
	if _, ok := b.sessions[sessionKey("abc")]; !ok {
		t.Fatal("session lost across restart")
	}
	if _, ok := b.sessions[sessionKey("expired")]; ok {
		t.Fatal("expired session kept")
	}
	ok := b.auth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	req := httptest.NewRequest("GET", "/api/state", nil)
	req.AddCookie(&http.Cookie{Name: "unbar_session", Value: "abc"})
	rec := httptest.NewRecorder()
	ok(rec, req)
	if rec.Code != 200 {
		t.Fatalf("auth after restart: %d", rec.Code)
	}
	if exp := b.sessions[sessionKey("abc")]; time.Until(exp) < sessionTTL-time.Hour {
		t.Fatalf("session not renewed: expires in %v", time.Until(exp))
	}
	if len(rec.Result().Cookies()) == 0 {
		t.Fatal("renewed cookie not set")
	}
	// Unknown session still rejected.
	req2 := httptest.NewRequest("GET", "/api/state", nil)
	req2.AddCookie(&http.Cookie{Name: "unbar_session", Value: "nope"})
	rec2 := httptest.NewRecorder()
	ok(rec2, req2)
	if rec2.Code != 401 {
		t.Fatalf("unknown session: %d", rec2.Code)
	}
}
