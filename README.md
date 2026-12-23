# ffmpeg-gui-quorator

Lightweight, cross-platform quorum witness (`voter_only`) for `ffmpeg-gui` `cluster_election` clusters (HA-3).

`ffmpeg-gui-quorator` acts as an independent 3rd tie-breaker voter so two `ffmpeg-gui` nodes can form a strict-majority `2 / 3` quorum without running a full third FFmpeg appliance or relying on L2/VRRP infrastructure.

---

## Key Capabilities

- **Quorator v1 Protocol Compatibility**: Implements `POST /api/peer-federation/v1/rpc` (and `/api/peers/rpc` alias) with `X-Peer-Key-ID` + `PeerCrypto` AES-256-GCM encryption, `±60s` replay protection, and `FGPEER-...` Join Tokens (`"role": "voter_only"`).
- **Strict Witness Isolation**: Whitelists only `PING` (protocol v2), `HA_ELECTION_VOTE`, `HA_ELECTION_STEPDOWN`, and `HA_ELECTION_STATUS`. Rejects replication, sync, or discovery RPCs with `403`.
- **Monotonic Lease Engine**: Stores active per-trigger leases in RAM using monotonic timestamps immune to NTP clock jumps, plus a 50-entry failover transition ring buffer.
- **Zero-Web-UI Headless Daemon & CLI**: Single static Go binary (`CGO_ENABLED=0`) designed for `systemd` or Docker, managed locally via a Unix Domain Socket (`/run/ffmpeg-gui-quorator/ctl.sock`) without exposing extra TCP ports.
- **Native Desktop App (Wails v2)**: Optional GUI for Linux, Windows, and macOS sharing the exact same Go engine via native Wails bindings (no embedded web server), with optional system tray, 3 languages (`EN` / `ES` / `CA`), and the 5 themes from `ffmpeg-gui`.

---

## Headless Linux Installation (`systemd`)

1. Build or download the static daemon binary and run the installer:
   ```bash
   make build-daemon
   sudo ./scripts/install.sh --system
   ```
   Or pass parameters non-interactively:
   ```bash
   sudo ./scripts/install.sh --system --name Quorator-Studio --bind 0.0.0.0 --port 9443 --tls auto -y
   ```
   User-space installation is also supported via `./scripts/install.sh --user`.

2. Configuration lives in `/etc/ffmpeg-gui-quorator/quorator.conf` (`~/.config/ffmpeg-gui-quorator/quorator.conf` in `--user` mode):
   ```ini
   [witness]
   name = Quorator-Witness

   [rpc]
   bind = 0.0.0.0
   port = 9443

   [tls]
   mode = auto
   cert_file =
   key_file =

   [storage]
   data_dir = /var/lib/ffmpeg-gui-quorator

   [control]
   socket = /run/ffmpeg-gui-quorator/ctl.sock

   [logging]
   level = info
   format = text
   file =

   [discovery]
   beacon_enabled = true
   beacon_port = 59990
   beacon_interval_seconds = 5
   contenders =
   ```
   - `tls.mode`: `auto` (persistent self-signed ECDSA P-256 cert), `custom` (`cert_file` / `key_file`), or `off` (plain HTTP; RPC payloads remain AES-256-GCM encrypted).
   - `logging.file`: empty by default writes to `stderr`, captured by `systemd` / `journald` (`journalctl -u ffmpeg-gui-quorator -f`).

3. Generate a Join Token and inspect status:
   ```bash
   sudo ffmpeg-gui-quorator token create --alias Studio-Cluster
   sudo ffmpeg-gui-quorator status
   ```

---

## CLI Reference

```text
ffmpeg-gui-quorator serve [--config ...] [--listen ...] [--tls ...] [--name ...]
ffmpeg-gui-quorator status [--json]
ffmpeg-gui-quorator events [--limit 50] [--json]
ffmpeg-gui-quorator token create [--alias ...] [--endpoint ...] [--offline] [--json]
ffmpeg-gui-quorator token list [--offline] [--json]
ffmpeg-gui-quorator token suspend|activate|revoke|delete <token_id> [--offline]
ffmpeg-gui-quorator lease release <trigger_key> [--json]
ffmpeg-gui-quorator reload
ffmpeg-gui-quorator announce [--json]
ffmpeg-gui-quorator version [--json]
```

---

## Pairing with `ffmpeg-gui`

1. Generate a Join Token in `ffmpeg-gui-quorator` (`token create` or **+ Generate Witness Token** in the Desktop app).
2. In **both** `ffmpeg-gui` nodes, open **Settings → Cluster & Peers → Connect Remote Peer** and paste the `FGPEER-...` token.
3. `ffmpeg-gui` registers the witness automatically with role `voter_only` and includes it in `cluster_election` quorum calculation (`2 / 3`).

---

## Docker Deployment

```bash
docker build -f packaging/docker/Dockerfile -t ffmpeg-gui-quorator:latest .
docker run -d --name quorator \
  -p 9443:9443 \
  -v quorator_data:/var/lib/ffmpeg-gui-quorator \
  ffmpeg-gui-quorator:latest
docker exec quorator ffmpeg-gui-quorator token create --alias Studio-Cluster
```

---

## Desktop App Build (Wails v2)

On Debian 13 (Trixie) / Ubuntu 24+, install GTK3 and WebKit2GTK 4.1 development libraries (`libgtk-3-dev`, `libwebkit2gtk-4.1-dev`) and Wails v2 CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`), then run:

```bash
make build-desktop
```

(`Makefile` automatically detects `webkit2gtk-4.1` via `pkg-config` and passes `-tags webkit2_41` to `wails build`.)

---

## Running Tests

```bash
make test          # Go unit tests with -race detector
make test-e2e      # Real Python PeerCrypto <-> Go daemon E2E suite (auto & off TLS)
cd frontend && npm test && npm run build
```
