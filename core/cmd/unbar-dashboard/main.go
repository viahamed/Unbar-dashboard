package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/viahamed/unbar-dashboard/core"
	"golang.org/x/crypto/acme/autocert"
	"golang.org/x/crypto/pbkdf2"
)

const version = "1.0.3"

//go:embed dashboard.html
var dashboardHTML []byte

//go:embed assets
var dashboardAssets embed.FS

type Server struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Zone    string `json:"zone"`
	Pubkey  string `json:"pubkey"`
	Country string `json:"country,omitempty"`
	Source  string `json:"source,omitempty"`
	Latency int64  `json:"latencyMs,omitempty"`
}

type Config struct {
	SocksPort         int                 `json:"socksPort"`
	DashboardPort     int                 `json:"dashboardPort"`
	Domain            string              `json:"domain,omitempty"`
	PasswordHash      string              `json:"passwordHash"`
	Fastest           bool                `json:"fastest"`
	AutoSwitch        bool                `json:"autoSwitch"`
	AutoConnect       bool                `json:"autoConnect"`
	SmartRestart      *bool               `json:"smartRestart,omitempty"`
	ManualOff         bool                `json:"manualOff,omitempty"`
	DetailedLogs      bool                `json:"detailedLogs,omitempty"`
	TCPMode           bool                `json:"tcpMode,omitempty"`
	SocksUser         string              `json:"socksUser,omitempty"`
	SocksPass         string              `json:"socksPass,omitempty"`
	IPv6              *bool               `json:"ipv6,omitempty"`
	SelectedID        int64               `json:"selectedId,omitempty"`
	SubscriptionURL   string              `json:"subscriptionUrl,omitempty"`
	Resolvers         []string            `json:"resolvers,omitempty"` // legacy: Built-in saved pool
	ResolverMode      string              `json:"resolverMode,omitempty"`
	CustomResolvers   []string            `json:"customResolvers,omitempty"`
	ImportedResolvers []string            `json:"importedResolvers,omitempty"`
	ImportFileName    string              `json:"importFileName,omitempty"`
	ImportedAt        int64               `json:"importedAt,omitempty"`
	SavedPools        map[string][]string `json:"savedPools,omitempty"`
	NetworkPoolOrder  []string            `json:"networkPoolOrder,omitempty"`
	Servers           []Server            `json:"servers,omitempty"`
	NextID            int64               `json:"nextId,omitempty"`
}

// tcpModeValue maps the dashboard's Android-like TCP mode switch to
// the core exactly as Android does: off is "auto" (UDP first, TCP only
// where UDP fails); on is "on" (UDP+TCP paths to every resolver).
func tcpModeValue(enabled bool) string {
	if enabled {
		return "on"
	}
	return "auto"
}
func scanTransport(enabled bool) string {
	if enabled {
		return "udptcp"
	}
	return "udp"
}
func (c Config) ipv6Enabled() bool         { return c.IPv6 == nil || *c.IPv6 }
func (c Config) smartRestartEnabled() bool { return c.SmartRestart == nil || *c.SmartRestart }
func (a *App) tcpEnabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.TCPMode
}

type App struct {
	mu          sync.Mutex
	cfgPath     string
	dataDir     string
	cfg         Config
	control     *core.ControlServer
	controlURL  string
	token       string
	client      *http.Client
	sessions    map[string]time.Time
	attempts    map[string][]time.Time
	logs        []string
	connected   int64
	lastError   string
	lastScan    time.Time
	scanSaved   bool
	scanPoolKey string
	manualOff   bool
	started     time.Time
	restartHook func() // test seam; nil in production
	smart       *smartRestart
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("unbar-dashboard", version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "init" {
		if err := runInit(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	fs := flag.NewFlagSet("unbar-dashboard", flag.ExitOnError)
	cfgPath := fs.String("config", "/etc/unbar-dashboard/config.json", "config file")
	dataDir := fs.String("data", "/var/lib/unbar-dashboard", "data directory")
	_ = fs.Parse(os.Args[1:])
	app, err := NewApp(*cfgPath, *dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	cfgPath := fs.String("config", "/etc/unbar-dashboard/config.json", "")
	socks := fs.Int("socks-port", 1080, "")
	dash := fs.Int("dashboard-port", 2087, "")
	domain := fs.String("domain", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
	if err != nil {
		return err
	}
	password := strings.TrimRight(string(pw), "\r\n")
	if len(password) < 8 {
		return errors.New("dashboard password must be at least 8 characters")
	}
	cfg := Config{SocksPort: *socks, DashboardPort: *dash, Domain: strings.TrimSpace(*domain), AutoConnect: true, NextID: 1}
	if old, err := loadConfig(*cfgPath); err == nil {
		cfg = old
		cfg.SocksPort, cfg.DashboardPort, cfg.Domain = *socks, *dash, strings.TrimSpace(*domain)
	}
	cfg.PasswordHash = hashPassword(password)
	return saveConfig(*cfgPath, cfg)
}

func NewApp(cfgPath, dataDir string) (*App, error) {
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		return nil, err
	}
	cfg.migrateResolvers()
	if cfg.SocksPort == 0 {
		cfg.SocksPort = 1080
	}
	if cfg.DashboardPort == 0 {
		cfg.DashboardPort = 2087
	}
	if cfg.NextID == 0 {
		cfg.NextID = 1
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tokenBytes)
	ctl := core.NewControlServer(token)
	ctl.SetDefaultProxyPorts(cfg.SocksPort, 0)
	ctl.SetGeoDir(filepath.Join(dataDir, "geo"))
	addr, err := ctl.Start("127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	app := &App{cfgPath: cfgPath, dataDir: dataDir, cfg: cfg, control: ctl, token: token,
		controlURL: "http://" + addr.String(), client: &http.Client{Timeout: 90 * time.Second},
		sessions: loadSessions(dataDir), attempts: map[string][]time.Time{}, started: time.Now()}
	app.manualOff = cfg.ManualOff
	app.smart = newSmartRestart(dataDir, app.log)
	app.smart.enabled = cfg.smartRestartEnabled()
	app.smart.restartFn = func() { app.restartServiceSoon("smart restart: sustained low quality") }
	log.SetFlags(0)
	log.SetOutput(coreLogWriter{app: app})
	return app, nil
}

func (a *App) Run() error {
	a.log("unbar-dashboard " + version + " started")
	if a.cfg.smartRestartEnabled() {
		a.log("smart-restart active: sustained quality below 50% restarts the service (max 3 attempts, then silence, max 6/day)")
	} else {
		a.log("smart-restart off")
	}
	go a.watchdog()
	mux := http.NewServeMux()
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/manifest.webmanifest", serveAsset("assets/manifest.webmanifest", "application/manifest+json"))
	mux.HandleFunc("/sw.js", serveAsset("assets/sw.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("/assets/", serveEmbeddedAsset)
	mux.HandleFunc("/icons/", serveEmbeddedAsset)
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
	})
	mux.HandleFunc("/api/login", a.handleLogin)
	mux.HandleFunc("/api/logout", a.auth(a.handleLogout))
	mux.HandleFunc("/api/state", a.auth(a.handleState))
	mux.HandleFunc("/api/connect", a.auth(a.handleConnect))
	mux.HandleFunc("/api/disconnect", a.auth(a.handleDisconnect))
	mux.HandleFunc("/api/restart", a.auth(a.handleRestart))
	mux.HandleFunc("/api/servers/add", a.auth(a.handleAddServer))
	mux.HandleFunc("/api/servers/delete", a.auth(a.handleDeleteServer))
	mux.HandleFunc("/api/servers/select", a.auth(a.handleSelectServer))
	mux.HandleFunc("/api/servers/test", a.auth(a.handleTestServer))
	mux.HandleFunc("/api/subscription", a.auth(a.handleSubscription))
	mux.HandleFunc("/api/resolvers", a.auth(a.handleResolvers))
	mux.HandleFunc("/api/resolvers/import", a.auth(a.handleResolversImport))
	mux.HandleFunc("/api/resolvers/clear", a.auth(a.handleResolversClear))
	mux.HandleFunc("/api/resolvers/list", a.auth(a.handleResolversList))
	mux.HandleFunc("/api/scan/start", a.auth(a.handleScanStart))
	mux.HandleFunc("/api/scan/stop", a.auth(a.handleScanStop))
	mux.HandleFunc("/api/settings", a.auth(a.handleSettings))
	mux.HandleFunc("/api/backup", a.auth(a.handleBackup))
	mux.HandleFunc("/api/restore", a.auth(a.handleRestore))
	addr := net.JoinHostPort("0.0.0.0", strconv.Itoa(a.cfg.DashboardPort))
	srv := &http.Server{Addr: addr, Handler: securityHeaders(mux), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	if a.cfg.Domain == "" {
		a.log("dashboard HTTP on " + addr)
		return srv.ListenAndServe()
	}
	certDir := filepath.Join(a.dataDir, "certs")
	_ = os.MkdirAll(certDir, 0o700)
	manager := &autocert.Manager{Prompt: autocert.AcceptTOS, HostPolicy: autocert.HostWhitelist(a.cfg.Domain), Cache: autocert.DirCache(certDir)}
	srv.TLSConfig = manager.TLSConfig()
	srv.TLSConfig.MinVersion = tls.VersionTLS12
	// ACME validation ports are fixed: HTTP-01 on 80, TLS-ALPN-01 on 443.
	// Dashboard itself stays on the custom port. Failures here are logged
	// because one of the two may already be used by 3x-ui or another app.
	go func() {
		if err := http.ListenAndServe(":80", manager.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://"+a.cfg.Domain+":"+strconv.Itoa(a.cfg.DashboardPort)+r.URL.RequestURI(), http.StatusFound)
		}))); err != nil {
			a.log("ACME HTTP-01 listener unavailable: " + err.Error())
		}
	}()
	if a.cfg.DashboardPort != 443 {
		go func() {
			tlsCfg := manager.TLSConfig()
			tlsCfg.MinVersion = tls.VersionTLS12
			ln, err := tls.Listen("tcp", ":443", tlsCfg)
			if err != nil {
				a.log("ACME TLS-ALPN listener unavailable: " + err.Error())
				return
			}
			_ = srv.Serve(ln)
		}()
	}
	a.log("dashboard HTTPS on " + addr + " for " + a.cfg.Domain)
	return srv.ListenAndServeTLS("", "")
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/" {
			h.Set("Cache-Control", "no-store")
		} else {
			h.Set("Cache-Control", "public, max-age=86400")
		}
		next.ServeHTTP(w, r)
	})
}

func notFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("404\n"))
}

// serveEmbeddedAsset serves only exact embedded files. Directory URLs and
// unknown paths get the same generic 404, so the dashboard exposes no
// file listing or route inventory to scanners.
func serveEmbeddedAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		notFound(w)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if strings.HasPrefix(path, "icons/") {
		path = "assets/" + path
	}
	if path == "" || strings.HasSuffix(path, "/") || strings.Contains(path, "..") {
		notFound(w)
		return
	}
	b, err := dashboardAssets.ReadFile(path)
	if err != nil {
		notFound(w)
		return
	}
	switch {
	case strings.HasSuffix(path, ".png"):
		w.Header().Set("Content-Type", "image/png")
	case strings.HasSuffix(path, ".woff2"):
		w.Header().Set("Content-Type", "font/woff2")
	default:
		notFound(w)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(b)
	}
}

type coreLogWriter struct{ app *App }

func (w coreLogWriter) Write(p []byte) (int, error) {
	w.app.mu.Lock()
	detailed := w.app.cfg.DetailedLogs
	w.app.mu.Unlock()
	if detailed {
		for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
			if strings.TrimSpace(line) != "" {
				w.app.log("core " + line)
			}
		}
	} else {
		_, _ = os.Stderr.Write(p)
	}
	return len(p), nil
}

func (a *App) log(msg string) {
	line := time.Now().Format("2006-01-02 15:04:05") + " " + msg
	a.mu.Lock()
	a.logs = append(a.logs, line)
	if len(a.logs) > 2000 {
		a.logs = a.logs[len(a.logs)-2000:]
	}
	a.mu.Unlock()
	fmt.Println(line)
	f, err := os.OpenFile(filepath.Join(a.dataDir, "unbar-dashboard.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
		if st, e := f.Stat(); e == nil && st.Size() > 2<<20 {
			_ = os.Rename(filepath.Join(a.dataDir, "unbar-dashboard.log"), filepath.Join(a.dataDir, "unbar-dashboard.log.1"))
		}
	}
}

func loadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func saveConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (a *App) saveLocked() error { return saveConfig(a.cfgPath, a.cfg) }

func hashPassword(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := pbkdf2.Key([]byte(password), salt, 210000, 32, sha256.New)
	return "pbkdf2-sha256$210000$" + base64.StdEncoding.EncodeToString(salt) + "$" + base64.StdEncoding.EncodeToString(key)
}

func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iter, _ := strconv.Atoi(parts[1])
	salt, e1 := base64.StdEncoding.DecodeString(parts[2])
	want, e2 := base64.StdEncoding.DecodeString(parts[3])
	if e1 != nil || e2 != nil || iter < 10000 {
		return false
	}
	got := pbkdf2.Key([]byte(password), salt, iter, len(want), sha256.New)
	return subtle.ConstantTimeCompare(got, want) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}
func decode(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
}

func serveAsset(path, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := dashboardAssets.ReadFile(path)
		if err != nil {
			notFound(w)
			return
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(b)
	}
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		notFound(w)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(dashboardHTML)
}

// Sessions survive service restarts (deploys, settings restarts) and slide:
// an active dashboard stays signed in, instead of being kicked out every
// restart or after a fixed 12 hours. Only the SHA-256 of each session id is
// stored, in a 0600 file in the data directory.
const sessionTTL = 30 * 24 * time.Hour

func sessionKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func loadSessions(dataDir string) map[string]time.Time {
	sessions := map[string]time.Time{}
	if dataDir == "" {
		return sessions
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "sessions.json"))
	if err != nil {
		return sessions
	}
	var stored map[string]time.Time
	if json.Unmarshal(b, &stored) != nil {
		return sessions
	}
	now := time.Now()
	for k, exp := range stored {
		if now.Before(exp) {
			sessions[k] = exp
		}
	}
	return sessions
}

// saveSessionsLocked persists sessions; caller holds a.mu.
func (a *App) saveSessionsLocked() {
	if a.dataDir == "" {
		return
	}
	b, err := json.Marshal(a.sessions)
	if err != nil {
		return
	}
	tmp := filepath.Join(a.dataDir, "sessions.json.tmp")
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, filepath.Join(a.dataDir, "sessions.json"))
	}
}

func sessionCookie(id string, secure bool) *http.Cookie {
	return &http.Cookie{Name: "unbar_session", Value: id, Path: "/", HttpOnly: true,
		Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())}
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method not allowed")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	now := time.Now()
	a.mu.Lock()
	recent := a.attempts[ip][:0]
	for _, t := range a.attempts[ip] {
		if now.Sub(t) < 10*time.Minute {
			recent = append(recent, t)
		}
	}
	a.attempts[ip] = recent
	blocked := len(recent) >= 8
	hash := a.cfg.PasswordHash
	a.mu.Unlock()
	if blocked {
		writeErr(w, 429, "too many attempts; wait 10 minutes")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if decode(r, &req) != nil || !verifyPassword(req.Password, hash) {
		a.mu.Lock()
		a.attempts[ip] = append(a.attempts[ip], now)
		a.mu.Unlock()
		writeErr(w, 401, "wrong password")
		return
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	a.mu.Lock()
	delete(a.attempts, ip)
	a.sessions[sessionKey(id)] = now.Add(sessionTTL)
	a.saveSessionsLocked()
	a.mu.Unlock()
	http.SetCookie(w, sessionCookie(id, r.TLS != nil))
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("unbar_session")
		if err != nil {
			writeErr(w, 401, "login required")
			return
		}
		now := time.Now()
		a.mu.Lock()
		exp, ok := a.sessions[sessionKey(c.Value)]
		if ok && now.After(exp) {
			delete(a.sessions, sessionKey(c.Value))
			a.saveSessionsLocked()
			ok = false
		}
		// Sliding renewal, at most once a day per session: active use
		// keeps the dashboard signed in instead of a fixed deadline.
		renew := ok && time.Until(exp) < sessionTTL-24*time.Hour
		if renew {
			a.sessions[sessionKey(c.Value)] = now.Add(sessionTTL)
			a.saveSessionsLocked()
		}
		a.mu.Unlock()
		if !ok {
			writeErr(w, 401, "login required")
			return
		}
		if renew {
			http.SetCookie(w, sessionCookie(c.Value, r.TLS != nil))
		}
		next(w, r)
	}
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("unbar_session"); err == nil {
		a.mu.Lock()
		delete(a.sessions, sessionKey(c.Value))
		a.saveSessionsLocked()
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: "unbar_session", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) coreCall(method, path string, body any) (map[string]any, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.controlURL+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		msg, _ := out["error"].(string)
		if msg == "" {
			msg = resp.Status
		}
		return out, errors.New(msg)
	}
	return out, nil
}

func (a *App) status() map[string]any {
	st, err := a.coreCall(http.MethodGet, "/v1/status", nil)
	if err != nil {
		return map[string]any{"connected": false, "state": "error", "error": err.Error()}
	}
	return st
}
func topVerifiedResolvers(verified []any) []string {
	var list []string
	seen := map[string]bool{}
	for _, item := range verified {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		addr, _ := m["addr"].(string)
		if addr == "" {
			addr, _ = m["ip"].(string)
		}
		if addr != "" && !seen[addr] {
			seen[addr] = true
			list = append(list, addr)
			if len(list) == 24 {
				break
			}
		}
	}
	return list
}
func (a *App) scanStatus() map[string]any {
	st, err := a.coreCall(http.MethodGet, "/v1/scan", nil)
	if err != nil {
		return map[string]any{"running": false, "error": err.Error()}
	}
	// Save the current top 24 as soon as stage 2 has verified
	// enough resolvers, and keep refreshing it while vetting runs.
	// Waiting for done left Saved at 0 for the whole vetting stage
	// (and forever if the user stopped the scan there).
	if verified, ok := st["verified"].([]any); ok {
		if list := topVerifiedResolvers(verified); len(list) == 24 || (len(list) > 0 && st["done"] == true) {
			a.mu.Lock()
			// Save into the pool of the list the scan was for (pinned
			// at scan start), and never re-save a finished scan over
			// a list the user has since edited.
			if !a.scanSaved && a.scanPoolKey != "" {
				old := a.cfg.SavedPools[a.scanPoolKey]
				changed := len(old) != len(list)
				if !changed {
					for i := range list {
						if old[i] != list[i] {
							changed = true
							break
						}
					}
				}
				if changed {
					a.cfg.savePool(a.scanPoolKey, list)
					_ = a.saveLocked()
					a.log(fmt.Sprintf("saved %d verified resolvers", len(list)))
				}
				if st["done"] == true {
					a.scanSaved = true
				}
			}
			a.mu.Unlock()
		}
	}
	return st
}

func publicServers(servers []Server) []map[string]any {
	out := []map[string]any{}
	for _, s := range servers {
		out = append(out, map[string]any{"id": s.ID, "name": s.Name, "zone": s.Zone, "country": s.Country, "source": s.Source, "latencyMs": s.Latency})
	}
	return out
}

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cfg := a.cfg
	logs := append([]string{}, a.logs...)
	connected := a.connected
	lastError := a.lastError
	a.mu.Unlock()
	network := networkResolvers()
	writeJSON(w, 200, map[string]any{
		"ok": true, "version": version, "status": a.status(), "scan": a.scanStatus(),
		"servers": publicServers(cfg.Servers), "connectedId": connected, "lastError": lastError,
		"settings": map[string]any{"socksPort": cfg.SocksPort, "dashboardPort": cfg.DashboardPort, "domain": cfg.Domain,
			"fastest": cfg.Fastest, "autoSwitch": cfg.AutoSwitch, "autoConnect": cfg.AutoConnect, "smartRestart": cfg.smartRestartEnabled(), "detailedLogs": cfg.DetailedLogs, "tcpMode": cfg.TCPMode, "ipv6": cfg.ipv6Enabled(), "selectedId": cfg.SelectedID, "socksUser": cfg.SocksUser, "socksPass": cfg.SocksPass,
			"subscriptionSet": cfg.SubscriptionURL != "", "resolverCount": len(cfg.pool(network)),
			"resolverMode": cfg.resolverMode(), "customResolvers": strings.Join(cfg.CustomResolvers, ", "),
			"customCount":    expandedCount(cfg.CustomResolvers),
			"importFileName": cfg.ImportFileName, "importedAt": cfg.ImportedAt,
			"importCount": len(cfg.ImportedResolvers), "importAddresses": addressCount(cfg.ImportedResolvers),
			"networkResolvers": network, "https": r.TLS != nil},
		"logs": logs, "uptimeSec": int(time.Since(a.started).Seconds()), "smartRestart": a.smartSnapshot(),
	})
}

func parseServerInput(input string) (Server, error) {
	input = strings.TrimSpace(input)
	type exported struct {
		Name    string `json:"name"`
		Zone    string `json:"zone"`
		Pubkey  string `json:"pubkey"`
		Country string `json:"country"`
	}
	var ex exported
	if strings.HasPrefix(strings.ToLower(input), "unbar://") {
		rest := input[len("unbar://"):]
		if strings.HasPrefix(strings.ToLower(rest), "import?") {
			u, err := url.Parse(input)
			if err != nil {
				return Server{}, err
			}
			rest = u.Query().Get("data")
		} else {
			rest = strings.Split(rest, "?")[0]
		}
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(rest))
		if err != nil {
			// Legacy zone?pubkey= form.
			u, e := url.Parse(input)
			if e != nil {
				return Server{}, errors.New("invalid unbar link")
			}
			ex.Zone = u.Host
			if z := u.Query().Get("zone"); z != "" {
				ex.Zone = z
			}
			ex.Pubkey = u.Query().Get("pubkey")
			if ex.Pubkey == "" {
				ex.Pubkey = u.Query().Get("key")
			}
			ex.Name = u.Query().Get("name")
			ex.Country = u.Query().Get("country")
		} else if err := json.Unmarshal(raw, &ex); err != nil {
			return Server{}, errors.New("invalid unbar link")
		}
	} else if strings.HasPrefix(input, "{") {
		if err := json.Unmarshal([]byte(input), &ex); err != nil {
			return Server{}, errors.New("invalid JSON config")
		}
	} else {
		raw, err := base64.RawURLEncoding.DecodeString(input)
		if err != nil || json.Unmarshal(raw, &ex) != nil {
			return Server{}, errors.New("invalid server config")
		}
	}
	ex.Zone = strings.TrimSpace(ex.Zone)
	ex.Pubkey = strings.TrimSpace(ex.Pubkey)
	if ex.Zone == "" || ex.Pubkey == "" {
		return Server{}, errors.New("zone and public key are required")
	}
	key, err := base64.StdEncoding.DecodeString(ex.Pubkey)
	if err != nil || len(key) != 32 {
		return Server{}, errors.New("public key must be base64 of 32 bytes")
	}
	if ex.Name == "" {
		ex.Name = ex.Zone
	}
	if ex.Country == "" {
		ex.Country = "IR"
	}
	return Server{Name: ex.Name, Zone: ex.Zone, Pubkey: ex.Pubkey, Country: ex.Country}, nil
}

func (a *App) addServerLocked(s Server) Server {
	for i, old := range a.cfg.Servers {
		if old.Zone == s.Zone && old.Pubkey == s.Pubkey {
			s.ID = old.ID
			a.cfg.Servers[i] = s
			return s
		}
	}
	s.ID = a.cfg.NextID
	a.cfg.NextID++
	a.cfg.Servers = append(a.cfg.Servers, s)
	if a.cfg.SelectedID == 0 {
		a.cfg.SelectedID = s.ID
	}
	return s
}

func (a *App) handleAddServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input  string `json:"input"`
		Name   string `json:"name"`
		Zone   string `json:"zone"`
		Pubkey string `json:"pubkey"`
	}
	if decode(r, &req) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	var s Server
	var err error
	if strings.TrimSpace(req.Input) != "" {
		s, err = parseServerInput(req.Input)
	} else {
		s = Server{Name: req.Name, Zone: req.Zone, Pubkey: req.Pubkey, Country: "IR"}
		if s.Name == "" {
			s.Name = s.Zone
		}
		key, e := base64.StdEncoding.DecodeString(strings.TrimSpace(s.Pubkey))
		if s.Zone == "" || e != nil || len(key) != 32 {
			err = errors.New("zone and a valid 32-byte base64 public key are required")
		}
	}
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.Source = "manual"
	a.mu.Lock()
	s = a.addServerLocked(s)
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	a.log("server added: " + s.Name)
	writeJSON(w, 200, map[string]any{"ok": true, "id": s.ID})
}

func (a *App) findServer(id int64) (Server, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.cfg.Servers {
		if s.ID == id {
			return s, true
		}
	}
	return Server{}, false
}

func (a *App) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	_ = decode(r, &req)
	a.mu.Lock()
	out := a.cfg.Servers[:0]
	for _, s := range a.cfg.Servers {
		if s.ID != req.ID {
			out = append(out, s)
		}
	}
	a.cfg.Servers = out
	if a.cfg.SelectedID == req.ID {
		a.cfg.SelectedID = 0
		if len(out) > 0 {
			a.cfg.SelectedID = out[0].ID
		}
	}
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
func (a *App) handleSelectServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	_ = decode(r, &req)
	if _, ok := a.findServer(req.ID); !ok {
		writeErr(w, 404, "server not found")
		return
	}
	a.mu.Lock()
	a.cfg.SelectedID = req.ID
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) testServer(s Server) int64 {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	plan, err := cfg.planScan(networkResolvers())
	if err != nil {
		return -1
	}
	out, err := a.coreCall(http.MethodPost, "/v1/test-server", map[string]any{"zone": s.Zone, "pubkey": s.Pubkey, "country": s.Country, "tcpMode": tcpModeValue(cfg.TCPMode), "ipv6": cfg.ipv6Enabled(), "resolverMode": plan.Mode, "resolvers": plan.Resolvers})
	if err != nil {
		return -1
	}
	if ok, _ := out["ok"].(bool); !ok {
		return -1
	}
	ms, _ := out["latencyMs"].(float64)
	return int64(ms)
}
func (a *App) handleTestServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	_ = decode(r, &req)
	s, ok := a.findServer(req.ID)
	if !ok {
		writeErr(w, 404, "server not found")
		return
	}
	ms := a.testServer(s)
	a.mu.Lock()
	for i := range a.cfg.Servers {
		if a.cfg.Servers[i].ID == s.ID {
			a.cfg.Servers[i].Latency = ms
		}
	}
	_ = a.saveLocked()
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": ms >= 0, "latencyMs": ms})
}

func (a *App) connectServer(s Server) error {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	plan, err := cfg.planConnect(networkResolvers())
	if err != nil {
		a.mu.Lock()
		a.lastError = err.Error()
		a.mu.Unlock()
		return err
	}
	_, err = a.coreCall(http.MethodPost, "/v1/connect", map[string]any{
		"name": s.Name, "zone": s.Zone, "pubkey": s.Pubkey, "country": s.Country, "tcpMode": tcpModeValue(cfg.TCPMode), "ipv6": cfg.ipv6Enabled(),
		"resolverMode": plan.Mode, "resolvers": plan.Resolvers, "discoveryCandidates": plan.Discovery,
		"userCandidates": plan.User, "probeResolvers": plan.Probe,
		"socksPort": cfg.SocksPort, "httpPort": 0, "lan": false,
		"proxyUser": cfg.SocksUser, "proxyPass": cfg.SocksPass, "auth": cfg.SocksUser != "", "geoBypass": false, "diagnosticLogs": cfg.DetailedLogs, "mode": "proxy"})
	a.mu.Lock()
	if err == nil {
		a.connected = s.ID
		a.manualOff = false
		a.cfg.ManualOff = false
		a.cfg.SelectedID = s.ID
		a.lastError = ""
		_ = a.saveLocked()
	} else {
		a.lastError = err.Error()
	}
	a.mu.Unlock()
	if err == nil {
		a.log("connected: " + s.Name + " SOCKS 127.0.0.1:" + strconv.Itoa(cfg.SocksPort))
	}
	return err
}

func (a *App) connectBest(preferred int64) error {
	a.mu.Lock()
	servers := append([]Server{}, a.cfg.Servers...)
	fastest := a.cfg.Fastest
	selected := a.cfg.SelectedID
	a.mu.Unlock()
	if len(servers) == 0 {
		return errors.New("no server added")
	}
	if preferred != 0 {
		selected = preferred
	}
	if fastest && len(servers) > 1 {
		type result struct {
			s  Server
			ms int64
		}
		results := make([]result, 0, len(servers))
		for _, s := range servers {
			ms := a.testServer(s)
			if ms >= 0 {
				results = append(results, result{s, ms})
			}
		}
		if len(results) == 0 {
			return errors.New("no server answered")
		}
		sort.Slice(results, func(i, j int) bool { return results[i].ms < results[j].ms })
		return a.connectServer(results[0].s)
	}
	for _, s := range servers {
		if s.ID == selected {
			return a.connectServer(s)
		}
	}
	return a.connectServer(servers[0])
}

func (a *App) handleConnect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	_ = decode(r, &req)
	if err := a.connectBest(req.ID); err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	if a.smart != nil {
		a.smart.manualReset()
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
func (a *App) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	a.manualOff = true
	a.cfg.ManualOff = true
	a.connected = 0
	_ = a.saveLocked()
	a.mu.Unlock()
	_, err := a.coreCall(http.MethodPost, "/v1/disconnect", map[string]any{})
	a.mu.Lock()
	a.connected = 0
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	a.log("disconnected")
	writeJSON(w, 200, map[string]any{"ok": true})
}

// restartServiceSoon exits the process after a short delay so the HTTP
// response reaches the dashboard first; systemd (Restart=always) brings
// the service straight back with the saved settings.
func (a *App) restartServiceSoon(reason string) {
	a.log("restarting service: " + reason)
	if a.restartHook != nil {
		a.restartHook()
		return
	}
	go func() { time.Sleep(700 * time.Millisecond); os.Exit(0) }()
}

func (a *App) handleRestart(w http.ResponseWriter, r *http.Request) {
	if a.smart != nil {
		a.smart.manualReset()
	}
	w.Header().Set("Connection", "close")
	writeJSON(w, 200, map[string]any{"ok": true, "restart": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	a.restartServiceSoon("requested from dashboard")
}

// parseSubscriptionBody accepts the formats produced by unbar-server and
// the other Unbar clients: a JSON array of config objects (the normal
// subscription file), a single config object, a JSON array of unbar://
// links, or one unbar:// link per line. Invalid entries are skipped so one
// bad entry cannot reject the whole subscription. Entry contents are never
// logged: they contain server public keys and zones.
func parseSubscriptionBody(body []byte) []Server {
	text := strings.TrimSpace(strings.TrimPrefix(string(body), "\uFEFF"))
	var entries []string
	switch {
	case strings.HasPrefix(text, "["):
		var rawEntries []json.RawMessage
		if json.Unmarshal([]byte(text), &rawEntries) != nil {
			return nil
		}
		for _, raw := range rawEntries {
			entry := strings.TrimSpace(string(raw))
			if strings.HasPrefix(entry, "\"") {
				var link string
				if json.Unmarshal(raw, &link) == nil {
					entry = link
				}
			}
			entries = append(entries, entry)
		}
	case strings.HasPrefix(text, "{"):
		// Also tolerate wrappers such as {"servers":[...]} while keeping
		// the canonical single-object form.
		var wrapper map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &wrapper) == nil {
			for _, key := range []string{"servers", "configs", "data"} {
				if raw, ok := wrapper[key]; ok {
					if servers := parseSubscriptionBody(raw); len(servers) > 0 {
						return servers
					}
				}
			}
		}
		entries = append(entries, text)
	default:
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			entries = append(entries, line)
		}
	}

	servers := make([]Server, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		s, err := parseServerInput(entry)
		if err != nil {
			continue
		}
		key := s.Zone + "\x00" + s.Pubkey
		if seen[key] {
			continue
		}
		seen[key] = true
		s.Source = "subscription"
		servers = append(servers, s)
	}
	return servers
}

func (a *App) handleSubscription(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	_ = decode(r, &req)
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		writeErr(w, 400, "subscription must be an HTTPS URL")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		writeErr(w, 502, "subscription download failed")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		writeErr(w, 502, "subscription returned "+resp.Status)
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	added := parseSubscriptionBody(body)
	if len(added) == 0 {
		writeErr(w, 400, "no Unbar servers in subscription")
		return
	}
	a.mu.Lock()
	kept := make([]Server, 0, len(a.cfg.Servers))
	for _, s := range a.cfg.Servers {
		if s.Source != "subscription" {
			kept = append(kept, s)
		}
	}
	a.cfg.Servers = kept
	a.cfg.SubscriptionURL = u.String()
	var firstAddedID int64
	for _, s := range added {
		saved := a.addServerLocked(s)
		if firstAddedID == 0 {
			firstAddedID = saved.ID
		}
	}
	selectedExists := false
	for _, s := range a.cfg.Servers {
		if s.ID == a.cfg.SelectedID {
			selectedExists = true
			break
		}
	}
	if !selectedExists {
		a.cfg.SelectedID = firstAddedID
	}
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	a.log(fmt.Sprintf("subscription updated: %d servers", len(added)))
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(added)})
}

func (a *App) handleScanStart(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	var selected *Server
	for i := range cfg.Servers {
		if cfg.Servers[i].ID == cfg.SelectedID {
			selected = &cfg.Servers[i]
		}
	}
	if selected == nil && len(cfg.Servers) > 0 {
		selected = &cfg.Servers[0]
	}
	if selected == nil {
		writeErr(w, 400, "add a server first")
		return
	}
	if err := a.startScan(*selected, cfg); err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// startScan scans the current resolver source's list and pins the
// pool its results save into.
func (a *App) startScan(selected Server, cfg Config) error {
	plan, err := cfg.planScan(networkResolvers())
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.scanSaved = false
	a.scanPoolKey = plan.PoolKey
	a.lastScan = time.Now()
	a.cfg.dropOtherPoolsOfKind(plan.PoolKey)
	_ = a.saveLocked()
	a.mu.Unlock()
	_, err = a.coreCall(http.MethodPost, "/v1/scan/start", map[string]any{"zone": selected.Zone, "pubkey": selected.Pubkey, "country": selected.Country, "tcpMode": tcpModeValue(cfg.TCPMode), "ipv6": cfg.ipv6Enabled(), "resolverMode": plan.Mode, "resolvers": plan.Resolvers, "scanOver": scanTransport(cfg.TCPMode)})
	if err != nil {
		return err
	}
	a.log("resolver scan started: " + plan.SourceMode)
	return nil
}
func (a *App) handleScanStop(w http.ResponseWriter, r *http.Request) {
	_, err := a.coreCall(http.MethodPost, "/v1/scan/stop", map[string]any{})
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func portFree(port int) bool {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SocksPort     int    `json:"socksPort"`
		DashboardPort int    `json:"dashboardPort"`
		Domain        string `json:"domain"`
		Fastest       bool   `json:"fastest"`
		AutoSwitch    bool   `json:"autoSwitch"`
		AutoConnect   bool   `json:"autoConnect"`
		SmartRestart  *bool  `json:"smartRestart"`
		TCPMode       bool   `json:"tcpMode"`
		SocksUser     string `json:"socksUser"`
		SocksPass     string `json:"socksPass"`
		IPv6          *bool  `json:"ipv6"`
		DetailedLogs  *bool  `json:"detailedLogs"`
		Password      string `json:"password"`
	}
	if decode(r, &req) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if req.SocksPort < 1 || req.SocksPort > 65535 || req.DashboardPort < 1 || req.DashboardPort > 65535 || req.SocksPort == req.DashboardPort {
		writeErr(w, 400, "ports must be different and between 1 and 65535")
		return
	}
	req.SocksUser = strings.TrimSpace(req.SocksUser)
	if (req.SocksUser == "") != (req.SocksPass == "") || len(req.SocksUser) > 64 || len(req.SocksPass) > 64 || strings.ContainsAny(req.SocksUser+req.SocksPass, " \t\r\n") {
		writeErr(w, 400, "SOCKS username and password must both be set (max 64 chars, no spaces) or both empty")
		return
	}
	req.Domain = strings.TrimSpace(strings.ToLower(req.Domain))
	if req.Domain != "" && (strings.Contains(req.Domain, "/") || strings.Contains(req.Domain, ":") || !strings.Contains(req.Domain, ".")) {
		writeErr(w, 400, "invalid domain")
		return
	}
	a.mu.Lock()
	old := a.cfg
	if req.SocksPort != old.SocksPort && !portFree(req.SocksPort) {
		a.mu.Unlock()
		writeErr(w, 409, "SOCKS port is in use")
		return
	}
	if req.DashboardPort != old.DashboardPort && !portFree(req.DashboardPort) {
		a.mu.Unlock()
		writeErr(w, 409, "dashboard port is in use")
		return
	}
	a.cfg.SocksPort = req.SocksPort
	a.cfg.DashboardPort = req.DashboardPort
	a.cfg.Domain = req.Domain
	a.cfg.Fastest = req.Fastest
	a.cfg.AutoSwitch = req.AutoSwitch
	a.cfg.AutoConnect = req.AutoConnect
	if req.SmartRestart != nil {
		a.cfg.SmartRestart = req.SmartRestart
	}
	a.cfg.TCPMode = req.TCPMode
	a.cfg.SocksUser = req.SocksUser
	a.cfg.SocksPass = req.SocksPass
	if req.IPv6 != nil {
		a.cfg.IPv6 = req.IPv6
	}
	if req.DetailedLogs != nil {
		a.cfg.DetailedLogs = *req.DetailedLogs
	}
	if req.Password != "" {
		if len(req.Password) < 8 {
			a.cfg = old
			a.mu.Unlock()
			writeErr(w, 400, "password must be at least 8 characters")
			return
		}
		a.cfg.PasswordHash = hashPassword(req.Password)
	}
	err := a.saveLocked()
	restart := req.DashboardPort != old.DashboardPort || req.Domain != old.Domain || req.SocksPort != old.SocksPort
	tcpChanged := req.TCPMode != old.TCPMode || (req.IPv6 != nil && *req.IPv6 != old.ipv6Enabled()) || req.SocksUser != old.SocksUser || req.SocksPass != old.SocksPass
	connectedID := a.connected
	passwordChanged := req.Password != ""
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if passwordChanged {
		keep := ""
		if c, err := r.Cookie("unbar_session"); err == nil {
			keep = sessionKey(c.Value)
		}
		a.mu.Lock()
		for k := range a.sessions {
			if k != keep {
				delete(a.sessions, k)
			}
		}
		a.saveSessionsLocked()
		a.mu.Unlock()
	}
	if req.SmartRestart != nil && a.smart != nil {
		a.smart.setEnabled(*req.SmartRestart)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "restart": restart})
	if req.DetailedLogs != nil && connectedID != 0 {
		_, _ = a.coreCall(http.MethodPost, "/v1/live-settings", map[string]any{"diagnosticLogs": *req.DetailedLogs})
		a.log(fmt.Sprintf("detailed logs %v", *req.DetailedLogs))
	}
	if tcpChanged && !restart && connectedID != 0 {
		// Apply the new transport immediately by reconnecting the same server.
		go func() {
			if srv, ok := a.findServer(connectedID); ok {
				_, _ = a.coreCall(http.MethodPost, "/v1/disconnect", map[string]any{})
				if err := a.connectServer(srv); err != nil {
					a.log("transport settings reconnect failed: " + err.Error())
				}
			}
		}()
	}
	if restart {
		a.log("settings changed; restarting service")
		go func() { time.Sleep(700 * time.Millisecond); os.Exit(0) }()
	}
}

func (a *App) handleBackup(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	cfg.PasswordHash = ""
	w.Header().Set("Content-Disposition", "attachment; filename=unbar-dashboard-backup.json")
	writeJSON(w, 200, cfg)
}
func (a *App) handleRestore(w http.ResponseWriter, r *http.Request) {
	var cfg Config
	if decode(r, &cfg) != nil || len(cfg.Servers) == 0 {
		writeErr(w, 400, "invalid backup")
		return
	}
	a.mu.Lock()
	cfg.PasswordHash = a.cfg.PasswordHash
	cfg.DashboardPort = a.cfg.DashboardPort
	cfg.Domain = a.cfg.Domain
	cfg.migrateResolvers()
	a.cfg = cfg
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "restart": true})
	go func() { time.Sleep(700 * time.Millisecond); os.Exit(0) }()
}

func (a *App) watchdog() {
	time.Sleep(2 * time.Second)
	lastTry := time.Time{}
	for {
		a.mu.Lock()
		cfg := a.cfg
		connected := a.connected
		manualOff := a.manualOff
		a.mu.Unlock()
		st := a.status()
		isConnected, _ := st["connected"].(bool)
		silent := int64(0)
		if v, ok := st["serverSilentMs"].(float64); ok {
			silent = int64(v)
		}
		if cfg.AutoConnect && !manualOff && len(cfg.Servers) > 0 && !isConnected && time.Since(lastTry) > 30*time.Second {
			lastTry = time.Now()
			if err := a.connectBest(0); err != nil {
				a.log("auto-connect failed: " + err.Error())
			}
		}
		if cfg.AutoSwitch && isConnected && len(cfg.Servers) > 1 && silent > 45000 && time.Since(lastTry) > 60*time.Second {
			lastTry = time.Now()
			a.log("server silent; auto-switching")
			_, _ = a.coreCall(http.MethodPost, "/v1/disconnect", map[string]any{})
			a.mu.Lock()
			a.connected = 0
			a.mu.Unlock()
			// Fastest-style test chooses a reachable replacement; selected
			// server in config is updated only on successful connect.
			oldFastest := cfg.Fastest
			a.mu.Lock()
			a.cfg.Fastest = true
			a.mu.Unlock()
			err := a.connectBest(0)
			a.mu.Lock()
			a.cfg.Fastest = oldFastest
			a.mu.Unlock()
			if err != nil {
				a.log("auto-switch failed: " + err.Error())
			}
			_ = connected
		}
		// Periodic rescan only when connected but no healthy resolver.
		healthy := 0
		if v, ok := st["healthyResolvers"].(float64); ok {
			healthy = int(v)
		}
		a.mu.Lock()
		lastScan := a.lastScan
		a.mu.Unlock()
		if isConnected && healthy == 0 && time.Since(lastScan) > 30*time.Minute {
			if s, ok := a.findServer(connected); ok {
				_ = a.startScan(s, cfg)
			}
		}
		if a.smart != nil {
			a.smart.tick(qualitySample(st, cfg, manualOff))
		}
		time.Sleep(5 * time.Second)
	}
}

func (a *App) smartSnapshot() map[string]any {
	if a.smart == nil {
		return map[string]any{"mode": "off"}
	}
	return a.smart.snapshot()
}
