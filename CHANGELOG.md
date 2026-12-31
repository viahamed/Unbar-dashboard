# Changelog

## 1.0.4 — 2026-12-31

- Soar core updated to **v0.2.7** (upstream server hello-overload fix and deploy docs; client protocol unchanged). Smart restart from 1.0.3 is unchanged.
- هستهٔ Soar به **v0.2.7** به‌روز شد. ری‌استارت هوشمند نسخهٔ 1.0.3 بدون تغییر ماند.

## 1.0.3 — 2026-12-31

- Smart restart, on by default with a Settings switch and a status line on Home: when both the displayed mean quality and the median quality of healthy resolvers stay below 50% for 3 minutes, the service restarts itself. At most 3 attempts per episode with 10- and 20-minute waits; if quality still does not recover it stays quiet for 1 hour, then 2 and 4 hours between single trial attempts, with an absolute cap of 6 automatic restarts per 24 hours. Counters and silence persist on disk across restarts, manual disconnect is remembered and never overridden, and unknown quality, scanning or an unestablished session never trigger a restart.
- ری‌استارت هوشمند با کلید تنظیمات و خط وضعیت در خانه: اگر میانگین و میانهٔ کیفیت هر دو ۳ دقیقه زیر ۵۰٪ بمانند سرویس راه‌اندازی مجدد می‌شود؛ حداکثر ۳ تلاش، بعد سکوت و سقف ۶ ری‌استارت در ۲۴ ساعت.

## 1.0.2 — 2026-12-26

- Mobile connection card tidied: Connect/Disconnect and Restart side by side at the top in both states, no empty space below the card, Local SOCKS5 / Username / Password stacked full-width with complete content, username/password left-to-right with only the show icon at right; health percent removed from the connection card (it has its own card below).
- All capsules and chips use Android shapes with centered text, including فا/EN, light/dark, Logout, Local SOCKS5, Username, Password and chart axis selectors; health percent is an Android-style capsule.
- Single light/dark toggle: tapping it switches mode; icon truly centered, moon in main colour, dark-mode sun in accent orange.
- Guide arrows point down when closed and up when open.
- Detailed logs switch in Logs for detailed tunnel and resolver diagnostics.
- Save button in Settings has clear spacing below the field above it.

## 1.0.1 — 2026-12-26

- Fixed the mobile connection card: Connect/Disconnect and Restart stay side by side at the top in both states, Local SOCKS5 is no longer clipped, and username/password are tidier.
- Centered the light/dark theme icon.

## 1.0.0 — 2026-12-26

First public release of Unbar Dashboard.

- Bilingual FA/EN dashboard: Home, Resolvers, Servers, Settings, Logs, Guide.
- Live connection stats, customizable resolver bubble chart (rank, quality,
  RTT, loss, DNS answer 512–1232, data, share, samples) and sortable table.
- Four resolver sources — Built-in, Custom, Import file, Network — with
  graphical three-stage scanning and a saved top-24 pool per source.
- Servers by `unbar://` link, JSON or manual entry; subscriptions in a
  collapsible card; Fastest and Auto switch.
- UDP / UDP+TCP transport and IPv6 switches in Resolvers; automatic service
  restart when the resolver source changes.
- Local SOCKS5 on loopback with optional username/password; dashboard by
  IP + HTTP or domain + HTTPS on a custom port; installable web app.
- Personalization: light/dark theme and free main/accent colours.
- Logs with copy and txt download; backup and restore.
- Security: PBKDF2 password hash, hashed persistent sessions with sliding
  30-day expiry, login rate limiting, strict cookies, full security
  headers, noindex, generic 404 and no file listing against scanning.
- Online installer always fetches the latest release with SHA-256
  verification; offline tar.gz packages for x86_64 and ARM64; upgrades keep
  settings, with automatic rollback and migration from unbar-linux.
