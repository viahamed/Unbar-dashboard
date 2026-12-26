# Changelog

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
