# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-12-24

First stable public release of `ffmpeg-gui-quorator`, a cross-platform `voter_only` quorum witness for `ffmpeg-gui` `cluster_election` (HA-3) clusters.

### Added
- **Quorator v1 Witness Engine & Monotonic Lease Store**: Wire-compatible `PeerCrypto` AES-256-GCM RPC server (`/api/peer-federation/v1/rpc`, `/api/peers/rpc`, `/healthz`) with `±60s` replay protection, strict `voter_only` isolation, NTP-immune monotonic RAM leases, and 50-entry failover transition log.
- **1-Token-Per-Node Peer Keys Management**: Dedicated Join Token per `ffmpeg-gui` node with non-blocking `SHARED (N IPs)` reuse guard, separated `Node Status` (`ONLINE`/`OFFLINE`/`UNREACHABLE`/`WAITING`), `Key Status` (`ENABLED`/`SUSPENDED`/`REVOKED`), and `Key Actions`.
- **Network Discovery & DHCP Resilience**: Secret-free LAN UDP broadcast beacon (`59990/udp`), optional encrypted unicast `contenders` for routed VLANs/VPNs, local IP drift watcher with auto-TLS SAN regeneration (`<hostname>.local`), and on-demand `Announce Now` / `ffmpeg-gui-quorator announce`.
- **Headless Linux Daemon & Packaging**: Static `CGO_ENABLED=0` binary (`linux/amd64`, `linux/arm64`) with zero Web UI, Unix Domain Socket CLI (`ctl.sock`), `systemd` unit, safe parameterized installer (`install.sh` / `uninstall.sh`), and multi-stage `Dockerfile`.
- **Native Desktop App (Wails v2)**: Linux (`-tags webkit2_41`), Windows (`.ico` wrapping and locked-OS-thread Win32 systray message loop), and macOS universal builds with 5 themes synced to `ffmpeg-gui`, `en`/`es`/`ca` i18n parity, and OS-native system tray integration.
- **Release Checksums (`.github/workflows/build-binaries.yml`)**: Generated `SHA256SUMS.txt` alongside all 5 downloadable release binaries.

### Changed
- Promoted validated `v0.5.2` codebase to `1.0.0` on `main` after full lab verification on Linux (`systemd` + Desktop + `test1`/`test5` HA-3 cluster) and Windows 11.

## [0.5.2] - 2026-12-24

### Fixed
- **Windows System Tray Context Menu & Quit (`internal/tray/backend_systray.go`)**:
  - Switched Windows tray initialization from `systray.RunWithExternalLoop` (whose `nativeStart` spawns a separate goroutine breaking Win32 `HWND` message-loop thread affinity) to `systray.Run` on a dedicated `runtime.LockOSThread()` goroutine, restoring the left/right-click context menu (`Show / Hide Window`, `Quit`) on Windows 10/11 while preserving `RunWithExternalLoop` on macOS.

## [0.5.1] - 2026-12-24

### Added
- **Dedicated `Node Status`, `Key Status`, and `Key Actions` Columns (`WitnessKeysView.tsx`, `en`/`es`/`ca`)**:
  - Split the former single `Status` column into `Node Status` (`ONLINE`, `OFFLINE`, `UNREACHABLE`, `WAITING`) reflecting live RPC/announce connectivity and `Key Status` (`ENABLED`, `SUSPENDED`, `REVOKED`, plus `SHARED` reuse badge) placed next to `Key Actions`, using calmer styling for `ENABLED` so it does not compete with live host health.
  - Removed the small inline dot next to `Last Seen`, keeping the timestamp clean with full ISO timestamp on hover.
- **Public Documentation & Firewall Port Matrix (`README.md`)**:
  - Updated documentation for `v0.5.1` covering the 1-token-per-node pairing flow, Peer Keys / Live Quorum views, Network Discovery & DHCP resilience, firewall ports (`9443/tcp`, `59990/udp`, optional unicast `8000/tcp`), and desktop screenshots.

### Fixed
- **Windows System Tray ICO Wrapping (`internal/tray/icon.go`, `backend_systray.go`, `tray_test.go`)**:
  - Wrapped caller-provided PNG icons (up to 256×256, encoding `256` as `0` per ICO spec) into a valid single-entry ICO container on Windows before passing them to `fyne.io/systray.SetIcon`.
- **Multi-Platform CI Workflow (`.github/workflows/build-binaries.yml`, `Makefile`)**:
  - Passed `-platform darwin/universal` for the macOS universal Wails build, added Go bin directory via `$GITHUB_PATH` for cross-platform Windows Git Bash compatibility, and removed the unused stale `VERSION ?= 0.1.0` variable from `Makefile`.

## [0.5.0] - 2026-12-23

### Added
- **Peer Keys Liveness & Unicast Connectivity Indicators (`internal/discovery`, `internal/control`, `WitnessKeysView.tsx`, `en`/`es`/`ca`)**:
  - Added per-contender structured `results` and concise error formatting (`timeout (8s)`, `connection refused`, etc.) with `httpClient.Timeout` raised to `8s` and `slog` logging on `AnnounceNow`.
  - Exposed `contender_errors` in `StatusResponse`, added a live/stale dot (`<= 45s` vs `> 45s`) next to `Last Seen`, and displayed an `UNREACHABLE` warning badge with hover details when a peer's last unicast announce fails.
- **Readable `Announce Now` Summary (`SettingsView.tsx`)**: Replaced raw error strings in the Settings footer with a concise partial-failure summary listing failed hosts and reasons.
- **CLI Human Alias (`cmd/ffmpeg-gui-quorator/main.go`)**: Updated `status` lease table header to `ACTIVE_NODE` and displayed `<alias> (<short-id>)`.

### Changed
- **Key Status Naming (`frontend/src/i18n/`, `HeaderBar.tsx`)**: Renamed key status `ACTIVE` → `ENABLED` (`HABILITADA`) and button `Activate` → `Enable` so `ACTIVE` exclusively denotes the cluster lease holder; removed the redundant `Copy` button next to `Witness UUID` in the header.
- **Safe Non-Interactive Installer (`scripts/install.sh`)**: Preserved an existing `quorator.conf` by default under `--yes` (added `--force-config` to explicitly overwrite) and updated the token creation example alias to `node1`.

## [0.4.1] - 2026-12-23

### Fixed
- **Per-Node Multi-Token Unicast Announce (`internal/discovery/service.go`)**: Prioritized tokens matching the contender hostname via `LastPeerIP`, counted `attempted`/`succeeded` once per contender URL, and stopped on the first `200 OK` so sibling node tokens no longer emit spurious `HTTP 401` errors under the 1-token-per-node model.
- **RPC Server TLS Handshake Log Noise (`internal/engine/quorator.go`)**: Routed `http.Server.ErrorLog` to `slog` at `DEBUG` level so rejected `verify=True` self-signed first-attempt probes from `ffmpeg-gui` do not flood `INFO` logs or stderr.

## [0.4.0] - 2026-12-23

### Added
- **Human Peer Alias Propagation (`internal/election/lease_store.go`, `internal/rpc/handler.go`, `LiveQuorumView.tsx`)**:
  - Propagated `candidate_name` / `node_name` (preferring the configured token alias) into `LeaseSnapshot.leader_alias` and `VoterEvent.node_alias` so `Live Quorum` displays human-readable peer names with compact short-IDs (full UUID in tooltip) across active leases and transition logs.

### Changed
- **Peer Keys & Unified ACTIVE Terminology (`frontend/src/i18n/`, `WitnessKeysView.tsx`, `LiveQuorumView.tsx`)**:
  - Renamed `Witness Keys` → `Peer Keys` across `en`/`es`/`ca`, removed redundant per-row `token_id` Copy buttons (retaining `Copy` in `GenerateTokenModal` for `FGPEER-...`), and unified lease terminology to `Active Node` / `ACTIVE`.

## [0.3.0] - 2026-12-23

### Added
- **Non-Blocking Multi-Peer Token Reuse Guard (`internal/store`, `internal/rpc`, `cmd/ffmpeg-gui-quorator`, `WitnessKeysView.tsx`)**:
  - Added an in-memory 90s rolling-window detector (`shared_peers`) that flags tokens simultaneously used by 2 or more distinct peer IPs without rejecting RPCs or triggering false positives on DHCP IP changes.
  - Added rate-limited structured warning logging (60s cooldown per token) in the RPC handler, `[SHARED:N]` marker in `ffmpeg-gui-quorator token list`, and an amber `SHARED (N IPs)` badge with peer tooltip in the Desktop `Witness Keys` table.

### Changed
- **1-Token-Per-Node UX (`frontend/src/i18n/`, `GenerateTokenModal.tsx`)**:
  - Updated `en`/`es`/`ca` copy across `GenerateTokenModal` and `WitnessKeysView` to state clearly that each Join Token belongs to a single `ffmpeg-gui` node, and cleared the prefilled `Studio-Cluster` alias default.

## [0.2.2] - 2026-12-23

### Fixed
- **Linux MATE System Tray Icon (`internal/tray/backend_unix.go`, `backend_systray.go`, `tray.go`, `main.go`, `app.go`)**:
  - Replaced `fyne.io/systray` on Linux/BSD with a pure-Go `org.kde.StatusNotifierItem` + `com.canonical.dbusmenu` backend (`github.com/godbus/dbus/v5`, zero CGo) that exports `IconName`, `IconThemePath`, and `IconPixmap` using the embedded `build/appicon.png`, fixing the missing-icon placeholder on MATE's `ayatana-indicator-application-service`.
  - Preserved `fyne.io/systray.RunWithExternalLoop` for Windows and macOS via `backend_systray.go`.

## [0.2.1] - 2026-12-23

### Fixed
- **Desktop System Tray Close-to-Tray (`internal/tray`, `app.go`)**:
  - Switched tray lifecycle from `systray.Register` (a no-op on Linux in `fyne.io/systray` v1.12.2) to `systray.RunWithExternalLoop`, added a private-connection D-Bus probe for `org.kde.StatusNotifierWatcher` (`probe_unix.go`), guarded shutdown with `sync.Once` + `recover()`, and logged tray readiness at startup so closing the window minimizes to tray reliably on MATE/Linux desktops.
- **Desktop Multi-Theme Dropdowns (`frontend/src/components/ThemedSelect.tsx`, `SettingsView.tsx`, `HeaderBar.tsx`, `GenerateTokenModal.tsx`)**:
  - Replaced all 5 native `<select>` elements with a reusable portal-rendered `<ThemedSelect>` driven directly by semantic CSS tokens (`--select-bg`, `--text-primary`, `--glass-border`, `brand-lime`) with keyboard navigation, auto-flip positioning, and live theme preview (reverting unsaved theme changes on unmount), resolving stale `studio-dark` dropdown rendering in WebKitGTK 2.54.

## [0.2.0] - 2026-12-23

### Added
- **Quorator Discovery & Announce v1 (`internal/discovery`, `internal/config`, `internal/netutil`, `internal/tlsutil`)**:
  - Added secret-free LAN UDP broadcast beacon on port `59990` (`app: "ffmpeg-gui-quorator"`, `DISCOVER_QUERY` unicast responder) with automatic fallback to send-only socket when UDP `59990` is already bound on the same host.
  - Added optional AES-256-GCM encrypted unicast announcer (`POST /api/peer-federation/v1/witness-announce`) for routed VLANs/VPNs via `[discovery] contenders`.
  - Added DHCP local IP drift watcher that re-announces immediately and regenerates auto-TLS ECDSA SANs (including `<hostname>.local`) if the new IP is not covered by the current certificate.
  - Added `announce` CLI subcommand, `POST /v1/announce` Unix control endpoint, `[discovery]` installer flags (`--beacon`, `--contenders`), Desktop `BEACON :<port>` badge, *Network Discovery & DHCP Resilience* settings block, and `Announce Now` button.
- **Desktop UX Improvements (`main.go`, `HeaderBar.tsx`, `WitnessKeysView.tsx`, `LiveQuorumView.tsx`, `SettingsView.tsx`, `index.css`)**:
  - Unified fixed-viewport desktop layout (`1060×700`, min `920×620`) with a 2-column scroll-free `Settings` grid, fixed-layout 5-column `Witness Keys` table, and bounded `Live Quorum` panes so switching tabs or languages (`EN`/`ES`/`CA`) no longer causes outer scrollbars or window reflows.
  - Enabled text selection (`select-text`) across lease/key tables and added one-click copy buttons for `token_id`.

## [0.1.0] - 2026-12-18

### Added
- **Quorator v1 Peer Federation Engine (`internal/crypto`, `internal/election`, `internal/store`, `internal/rpc`, `internal/engine`)**:
  - AES-256-GCM encrypted RPC server (`/api/peer-federation/v1/rpc` and `/api/peers/rpc` alias, `GET /healthz`) 100% wire-compatible with `ffmpeg-gui` `PeerCrypto` and `FGPEER-...` Join Tokens (`role: voter_only`).
  - Monotonic-clock exclusive lease store supporting `PING` (v2), `HA_ELECTION_VOTE` (including `preempt` contention tracking), `HA_ELECTION_STEPDOWN`, and `HA_ELECTION_STATUS` with a 50-entry failover event ring buffer and strict `403` isolation for non-witness actions.
  - Atomic `0600` JSON persistence (`state.json`) for witness UUID and multi-token lifecycle (`active` / `suspended` / `revoked`), plus configurable TLS (`auto` self-signed ECDSA P-256, `custom` PEM, or `off`).
- **Headless Daemon & Unix-Socket CLI (`cmd/ffmpeg-gui-quorator`)**:
  - Single static `CGO_ENABLED=0` binary with zero Web UI and zero extra TCP ports (`serve`, `status`, `events`, `token create|list|suspend|activate|revoke|delete`, `lease release`, `reload`, `version`).
  - INI configuration (`/etc/ffmpeg-gui-quorator/quorator.conf`), `log/slog` logging to `stderr`/`journald` (or optional file), and Unix Domain Socket control API (`/run/ffmpeg-gui-quorator/ctl.sock`).
- **Packaging & Verification (`packaging/`, `scripts/`, `.github/workflows/`)**:
  - Hardened `systemd` unit, parameterized `--system`/`--user` installer (`install.sh` / `uninstall.sh`), multi-stage `Dockerfile`, `Makefile`, and GitHub Actions multi-platform CI/release pipeline.
  - Real Python (`PeerCrypto`) <-> Go E2E interoperability suite (`scripts/test_e2e_python_go.py`).
- **Native Desktop App (`main.go`, `app.go`, `internal/tray`, `frontend/`)**:
  - Wails v2 desktop application (`-tags webkit2_41` on Debian 13+) with optional system tray (`fyne.io/systray`), Live Quorum TTL monitor, Witness Keys manager with LAN IP auto-detection, Settings view, 5 themes aligned with `ffmpeg-gui`, and `en`/`es`/`ca` i18n parity.
