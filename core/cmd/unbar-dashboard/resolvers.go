package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Resolver sources, like Android (and the Windows client):
//
// Built-in: the bundled Iran list with Discovery; the saved scan pool
// (best 24) seeds the session.
// Custom / Import: only the user's own list — typed in the dashboard
// or imported from a .txt file on the phone/computer. No bundled
// list, no Discovery. Each list keeps its own saved pool, keyed by a
// signature of the list, so an edited or newly imported list never
// reuses the previous list's resolvers.
// Network: only this server's own DNS servers (from resolv.conf),
// with a saved pool per network DNS set. Other modes do not add
// network DNS.
//
// A pool holds only the best 24 resolvers a scan verified, best
// first; every read and write enforces that cap.

const seedCount = 24
const maxNetworkPools = 16

func (c Config) resolverMode() string {
	switch strings.ToLower(strings.TrimSpace(c.ResolverMode)) {
	case "custom", "import", "network":
		return strings.ToLower(strings.TrimSpace(c.ResolverMode))
	default:
		return "builtin"
	}
}

// migrateResolvers folds the pre-source saved list into the Built-in
// pool and normalises the mode. Safe to call on every load/restore.
func (c *Config) migrateResolvers() {
	c.ResolverMode = c.resolverMode()
	if c.SavedPools == nil {
		c.SavedPools = map[string][]string{}
	}
	if len(c.Resolvers) > 0 && len(c.SavedPools["builtin"]) == 0 {
		c.SavedPools["builtin"] = capPool(c.Resolvers)
	}
	c.Resolvers = capPool(c.SavedPools["builtin"])
	for k, pool := range c.SavedPools {
		c.SavedPools[k] = capPool(pool)
	}
}

func capPool(list []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, a := range list {
		a = strings.TrimSpace(a)
		if a == "" || seen[strings.ToLower(a)] {
			continue
		}
		seen[strings.ToLower(a)] = true
		out = append(out, a)
		if len(out) == seedCount {
			break
		}
	}
	return out
}

// listSignature: 16 hex chars of SHA-256 over the normalised, sorted
// list (Android ResolverHealthStore.listSignature).
func listSignature(entries []string) string {
	norm := []string{}
	seen := map[string]bool{}
	for _, e := range entries {
		t := strings.ToLower(strings.TrimSpace(e))
		if t != "" && !seen[t] {
			seen[t] = true
			norm = append(norm, t)
		}
	}
	sort.Strings(norm)
	sum := sha256.Sum256([]byte(strings.Join(norm, ",")))
	return hex.EncodeToString(sum[:8])
}

// modeList is the user's list for the mode; empty in Built-in.
// network is this server's DNS list, read by the caller.
func (c Config) modeList(network []string) []string {
	switch c.resolverMode() {
	case "custom":
		return append([]string{}, c.CustomResolvers...)
	case "import":
		return append([]string{}, c.ImportedResolvers...)
	case "network":
		return append([]string{}, network...)
	default:
		return nil
	}
}

func (c Config) poolKey(network []string) string {
	mode := c.resolverMode()
	switch mode {
	case "custom", "import":
		return mode + "#" + listSignature(c.modeList(network))
	case "network":
		if len(network) == 0 {
			return ""
		}
		return "network#" + listSignature(network)
	default:
		return "builtin"
	}
}

// pool is the saved best-24 for the current list. Network pools keep
// only entries that are still this server's DNS servers.
func (c Config) pool(network []string) []string {
	key := c.poolKey(network)
	if key == "" {
		return nil
	}
	list := capPool(c.SavedPools[key])
	if c.resolverMode() != "network" {
		return list
	}
	allowed := map[string]bool{}
	for _, a := range network {
		allowed[strings.ToLower(a)] = true
	}
	out := []string{}
	for _, a := range list {
		if allowed[strings.ToLower(a)] {
			out = append(out, a)
		}
	}
	return out
}

// savePool stores scan results under key (pinned when the scan
// started, whatever list is shown when it finishes).
func (c *Config) savePool(key string, addrs []string) {
	if key == "" {
		return
	}
	if c.SavedPools == nil {
		c.SavedPools = map[string][]string{}
	}
	c.SavedPools[key] = capPool(addrs)
	if key == "builtin" {
		c.Resolvers = c.SavedPools[key]
	}
	if strings.HasPrefix(key, "network#") {
		order := []string{}
		for _, k := range c.NetworkPoolOrder {
			if k != key {
				order = append(order, k)
			}
		}
		order = append(order, key)
		for len(order) > maxNetworkPools {
			delete(c.SavedPools, order[0])
			order = order[1:]
		}
		c.NetworkPoolOrder = order
	}
}

// dropOtherPoolsOfKind: a scan of a Custom/Import list first deletes
// the saved results of every other list of that mode (Android).
func (c *Config) dropOtherPoolsOfKind(keepKey string) {
	kind := keepKey
	if i := strings.Index(keepKey, "#"); i >= 0 {
		kind = keepKey[:i]
	}
	if kind != "custom" && kind != "import" {
		return
	}
	for k := range c.SavedPools {
		if strings.HasPrefix(k, kind+"#") && k != keepKey {
			delete(c.SavedPools, k)
		}
	}
}

func (c *Config) clearPoolsOfKind(kind string) {
	for k := range c.SavedPools {
		if strings.HasPrefix(k, kind+"#") {
			delete(c.SavedPools, k)
		}
	}
}

type resolverPlan struct {
	Mode       string // core resolverMode: DISCOVERY or CUSTOM
	Resolvers  string
	Discovery  string
	User       string
	Probe      string
	PoolKey    string
	SourceMode string
}

func csv(list []string) string { return strings.Join(list, ",") }

func (c Config) planConnect(network []string) (resolverPlan, error) {
	mode := c.resolverMode()
	pool := c.pool(network)
	plan := resolverPlan{PoolKey: c.poolKey(network), SourceMode: mode}
	if mode == "builtin" {
		plan.Mode = "DISCOVERY"
		plan.Resolvers = csv(pool)
		plan.Probe = csv(pool)
		return plan, nil
	}
	list := c.modeList(network)
	plan.Mode = "CUSTOM"
	if len(list) == 0 && len(pool) == 0 {
		if mode == "network" {
			return plan, errors.New("no network DNS available right now")
		}
		return plan, errors.New("resolver list is empty")
	}
	if len(pool) > 0 {
		plan.Resolvers = csv(pool)
		inPool := map[string]bool{}
		for _, a := range pool {
			inPool[strings.ToLower(a)] = true
		}
		user := []string{}
		for _, a := range list {
			if !inPool[strings.ToLower(a)] {
				user = append(user, a)
			}
		}
		plan.User = csv(user)
		plan.Probe = csv(pool)
	} else {
		plan.Resolvers = csv(list)
		plan.Probe = csv(list)
	}
	return plan, nil
}

// planScan: Built-in scans the bundled list; every other mode scans
// exactly its own list. Server tests use the same plan.
func (c Config) planScan(network []string) (resolverPlan, error) {
	mode := c.resolverMode()
	plan := resolverPlan{PoolKey: c.poolKey(network), SourceMode: mode}
	if mode == "builtin" {
		plan.Mode = "DISCOVERY"
		return plan, nil
	}
	list := c.modeList(network)
	if len(list) == 0 {
		list = c.pool(network)
	}
	if len(list) == 0 {
		if mode == "network" {
			return plan, errors.New("no network DNS available right now")
		}
		return plan, errors.New("resolver list is empty")
	}
	plan.Mode = "CUSTOM"
	plan.Resolvers = csv(list)
	plan.Probe = csv(list)
	return plan, nil
}

// ---- resolver list text parsing (Custom box and file import) ----

// parseResolverText splits on commas, semicolons and whitespace.
// Each token is an IP, optionally with :port (default 53), or a CIDR
// range. IPv6 may be bare or bracketed. Invalid tokens are reported,
// never silently kept.
func parseResolverText(text string) (valid, invalid []string) {
	seen := map[string]bool{}
	seenBad := map[string]bool{}
	for _, token := range strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	}) {
		addr := normalizeResolverToken(token)
		if addr == "" {
			if !seenBad[token] {
				seenBad[token] = true
				invalid = append(invalid, token)
			}
			continue
		}
		if !seen[strings.ToLower(addr)] {
			seen[strings.ToLower(addr)] = true
			valid = append(valid, addr)
		}
	}
	return valid, invalid
}

func normalizeResolverToken(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	if i := strings.Index(token, "/"); i >= 0 {
		return normalizeRange(token, i)
	}
	host, port := token, 53
	if strings.HasPrefix(token, "[") {
		close := strings.Index(token, "]")
		if close < 0 {
			return ""
		}
		host = token[1:close]
		rest := token[close+1:]
		if rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return ""
			}
			p, err := strconv.Atoi(rest[1:])
			if err != nil || p < 1 || p > 65535 {
				return ""
			}
			port = p
		}
	} else if strings.Count(token, ":") == 1 {
		i := strings.Index(token, ":")
		p, err := strconv.Atoi(token[i+1:])
		if err != nil || p < 1 || p > 65535 {
			return ""
		}
		host, port = token[:i], p
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	if ip.To4() == nil {
		return "[" + ip.String() + "]:" + strconv.Itoa(port)
	}
	return ip.String() + ":" + strconv.Itoa(port)
}

// normalizeRange clears host bits ("5.200.14.7/24" -> "5.200.14.0/24").
// No port on a range.
func normalizeRange(token string, slash int) string {
	if strings.Index(token[slash+1:], "/") >= 0 {
		return ""
	}
	host := strings.Trim(token[:slash], "[]")
	prefix, err := strconv.Atoi(token[slash+1:])
	ip := net.ParseIP(host)
	if err != nil || ip == nil {
		return ""
	}
	bits := 32
	if ip.To4() == nil {
		bits = 128
	} else {
		ip = ip.To4()
	}
	if prefix < 0 || prefix > bits {
		return ""
	}
	masked := ip.Mask(net.CIDRMask(prefix, bits))
	return masked.String() + "/" + strconv.Itoa(prefix)
}

// addressCount is how many addresses the entries expand to (a /24
// counts 256); ranges wider than /20 count 0, as the core skips them.
func addressCount(entries []string) int64 {
	var total int64
	for _, e := range entries {
		i := strings.Index(e, "/")
		if i < 0 {
			total++
			continue
		}
		prefix, err := strconv.Atoi(e[i+1:])
		if err != nil {
			continue
		}
		bits := 32
		if strings.Contains(e[:i], ":") {
			bits = 128
		}
		if host := bits - prefix; host >= 0 && host <= 12 {
			total += 1 << uint(host)
		}
	}
	return total
}

func expandedCount(entries []string) int64 {
	if n := addressCount(entries); n < 5000 {
		return n
	}
	return 5000
}

// ---- Network source: this server's own DNS ----

// networkResolvers reads the system DNS servers. When systemd-resolved
// runs a stub (127.0.0.53), its upstream list is the real network DNS.
func networkResolvers() []string {
	if list := resolvConfServers("/run/systemd/resolve/resolv.conf"); len(list) > 0 {
		return list
	}
	return resolvConfServers("/etc/resolv.conf")
}

func resolvConfServers(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return parseResolvConf(string(b))
}

func parseResolvConf(text string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		ip := net.ParseIP(fields[1])
		if ip == nil || ip.IsUnspecified() || ip.IsLinkLocalUnicast() {
			continue
		}
		addr := normalizeResolverToken(fields[1])
		if addr != "" && !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	return out
}

// ---- dashboard API ----

func (a *App) scanRunning() bool {
	st, err := a.coreCall(http.MethodGet, "/v1/scan", nil)
	if err != nil {
		return false
	}
	running, _ := st["running"].(bool)
	return running
}

// POST /api/resolvers {mode} switches source; {mode:"custom",custom:"…"}
// also saves the typed list. Switching source (or saving a new custom
// list) restarts the service automatically so the new source applies
// at once instead of on the next connection.
func (a *App) handleResolvers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode   string `json:"mode"`
		Custom string `json:"custom"`
	}
	if decode(r, &req) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "builtin" && mode != "custom" && mode != "import" && mode != "network" {
		writeErr(w, 400, "unknown resolver source")
		return
	}
	if a.scanRunning() {
		writeErr(w, 409, "scan is running")
		return
	}
	var valid, invalid []string
	saveCustom := mode == "custom" && req.Custom != ""
	if saveCustom {
		valid, invalid = parseResolverText(req.Custom)
		if len(valid) == 0 {
			writeErr(w, 400, "no valid resolvers")
			return
		}
	}
	a.mu.Lock()
	changed := a.cfg.ResolverMode != mode
	a.cfg.ResolverMode = mode
	if saveCustom {
		a.cfg.CustomResolvers = valid
	}
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	a.log("resolver source: " + mode)
	restart := changed || saveCustom
	writeJSON(w, 200, map[string]any{"ok": true, "mode": mode, "count": len(valid), "invalid": len(invalid), "restart": restart})
	if restart {
		a.restartServiceSoon("resolver source changed to " + mode)
	}
}

// POST /api/resolvers/import {name, text} — a .txt file chosen on the
// phone/computer, read by the browser and sent as text.
func (a *App) handleResolversImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}
	if decode(r, &req) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if a.scanRunning() {
		writeErr(w, 409, "scan is running")
		return
	}
	valid, invalid := parseResolverText(req.Text)
	if len(valid) == 0 {
		writeErr(w, 400, "no valid resolvers in that file")
		return
	}
	name := filepath.Base(strings.TrimSpace(req.Name))
	if name == "" || name == "." || name == "/" {
		name = "resolvers.txt"
	}
	if len(name) > 120 {
		name = name[:120]
	}
	a.mu.Lock()
	a.cfg.ImportedResolvers = valid
	a.cfg.ImportFileName = name
	a.cfg.ImportedAt = time.Now().Unix()
	a.cfg.ResolverMode = "import"
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	a.log("resolver list imported: " + name)
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(valid), "addresses": addressCount(valid), "invalid": len(invalid), "restart": true})
	a.restartServiceSoon("resolver list imported")
}

// POST /api/resolvers/clear {mode:"custom"|"import"}
func (a *App) handleResolversClear(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	_ = decode(r, &req)
	if req.Mode != "custom" && req.Mode != "import" {
		writeErr(w, 400, "unknown resolver source")
		return
	}
	if a.scanRunning() {
		writeErr(w, 409, "scan is running")
		return
	}
	a.mu.Lock()
	active := a.cfg.ResolverMode == req.Mode
	if req.Mode == "custom" {
		a.cfg.CustomResolvers = nil
	} else {
		a.cfg.ImportedResolvers = nil
		a.cfg.ImportFileName = ""
		a.cfg.ImportedAt = 0
	}
	a.cfg.clearPoolsOfKind(req.Mode)
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "restart": active})
	if active {
		a.restartServiceSoon("active resolver list cleared")
	}
}

// GET /api/resolvers/list?mode=custom|import|network — View list.
func (a *App) handleResolversList(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	var list []string
	switch r.URL.Query().Get("mode") {
	case "custom":
		list = cfg.CustomResolvers
	case "import":
		list = cfg.ImportedResolvers
	case "network":
		list = networkResolvers()
	default:
		writeErr(w, 400, "unknown resolver source")
		return
	}
	if list == nil {
		list = []string{}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "resolvers": list})
}
