# ffmpeg-gui-quorator

Lightweight, cross-platform quorum witness (`voter_only`) for `ffmpeg-gui` `cluster_election` clusters (HA-3).

`ffmpeg-gui-quorator` acts as an independent 3rd tie-breaker voter so two `ffmpeg-gui` nodes can maintain a strict-majority `2 / 3` quorum without running a full third FFmpeg appliance or relying on L2/VRRP infrastructure.

---

## Screenshots

![Live Quorum Monitor](docs/assets/screenshot1.png)

![Authorized Peer Keys](docs/assets/screenshot3.png)

![Settings & Network Discovery](docs/assets/screenshot2.png)

---

## Key Capabilities

- **Quorator v1 Protocol Compatibility**: Implements `POST /api/peer-federation/v1/rpc` (and `/api/peers/rpc` alias) with `X-Peer-Key-ID` + `PeerCrypto` AES-256-GCM encryption, `±60s` replay protection, and `FGPEER-...` Join Tokens (`"role": "voter_only"`).
- **Strict Witness Isolation**: Whitelists only `PING` (protocol v2), `HA_ELECTION_VOTE`, `HA_ELECTION_STEPDOWN`, and `HA_ELECTION_STATUS`. Rejects replication, sync, or discovery RPCs with `403`.
- **Monotonic Lease Engine & Live Quorum View**: Tracks active per-trigger leases in RAM using monotonic timestamps immune to NTP clock jumps, plus a 50-entry failover transition ring buffer. Displays human-readable node aliases (`ACTIVE` lease holder), live TTL bar, and manual force-`Release`.
- **1-Token-Per-Node Peer Keys Management**: Each `ffmpeg-gui` node uses its own dedicated Peer Key. Separates live host health (**Node Status**: `ONLINE`, `OFFLINE`, `UNREACHABLE`, `WAITING`) from key lifecycle (**Key Status**: `ENABLED`, `SUSPENDED`, `REVOKED`), with a non-blocking `SHARED (N IPs)` warning badge if the same key is reused simultaneously from multiple peers.
- **Network Discovery & DHCP Resilience**: Emits secret-free LAN UDP broadcast beacons (`59990/udp`), supports optional AES-256-GCM encrypted unicast announcements (`contenders`) for routed VLANs/VPNs, watches local IP changes to re-announce and regenerate auto-TLS SANs (including `<hostname>.local`), and provides on-demand `Announce Now` / `ffmpeg-gui-quorator announce`.
- **Zero-Web-UI Headless Daemon & CLI**: Single static Go binary (`CGO_ENABLED=0`) designed for `systemd` or Docker, managed locally via a Unix Domain Socket (`/run/ffmpeg-gui-quorator/ctl.sock`) without exposing extra TCP ports.
- **Native Desktop App (Wails v2)**: Optional GUI for Linux, Windows, and macOS sharing the exact same Go engine via native Wails bindings (no embedded web server), with system tray support (pure-Go SNI backend on Linux/MATE, native `systray` with `.ico` wrapping on Windows/macOS), 3 languages (`EN` / `ES` / `CA`), and the 5 themes from `ffmpeg-gui`.

---

## Network & Firewall Ports

| Port | Protocol | Direction | Purpose |
| :--- | :--- | :--- | :--- |
| `9443` *(configurable)* | `TCP` | Inbound on Quorator | Encrypted Peer Federation RPC (`ffmpeg-gui` → Quorator) |
| `59990` *(configurable)* | `UDP` | Inbound broadcast on `ffmpeg-gui` nodes | LAN witness beacon for zero-config DHCP IP auto-recovery (same subnet) |
| `8000` / `8443` *(or configured port)* | `TCP` | Inbound on `ffmpeg-gui` nodes | Encrypted unicast `witness-announce` **only** when using routed VLANs/VPNs (`contenders`) |

If a host firewall (`ufw`, `nftables`, `firewalld`) is active on your `ffmpeg-gui` nodes, allow `59990/udp` inbound so LAN IP changes of the witness are picked up automatically:

```bash
# On each ffmpeg-gui node (same LAN as Quorator)
sudo ufw allow 59990/udp

# On the Quorator host (if firewall is enabled)
sudo ufw allow 9443/tcp
```

---

## Pairing with `ffmpeg-gui` (1 Peer Key per Node)

1. In `ffmpeg-gui-quorator`, generate **one dedicated Join Token per `ffmpeg-gui` node** (do not share the same token across multiple nodes):
   - Desktop app: **Peer Keys → + Generate Peer Key** (e.g. `node1`, then a second key for `node2`).
   - Headless CLI:
     ```bash
     sudo ffmpeg-gui-quorator token create --alias node1
     sudo ffmpeg-gui-quorator token create --alias node2
     ```
2. On each `ffmpeg-gui` node, open **Settings → Cluster & Peers → Connect Remote Peer** and paste its dedicated `FGPEER-...` token.
3. `ffmpeg-gui` registers the witness automatically with role `voter_only` and includes it in `cluster_election` quorum calculation (`2 / 3`).
4. On the **Peer Keys** view, verify that **Node Status** transitions from `WAITING` to `ONLINE` while **Key Status** stays `ENABLED`.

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
   User-space installation is also supported via `./scripts/install.sh --user`. Under `--yes`, an existing `quorator.conf` is preserved unless `--force-config` is passed.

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
   - `tls.mode`: `auto` (persistent self-signed ECDSA P-256 cert with auto-regenerated IP/`<hostname>.local` SANs), `custom` (`cert_file` / `key_file`), or `off` (plain HTTP; RPC payloads remain AES-256-GCM encrypted).
   - `logging.file`: empty by default writes to `stderr`, captured by `systemd` / `journald` (`journalctl -u ffmpeg-gui-quorator -f`).
   - `discovery.contenders`: optional comma-separated `ffmpeg-gui` base URLs (`http://10.10.20.11:8000, http://10.10.20.13:8000`) for encrypted unicast announcements across routed VLANs or VPNs. Leave empty when all nodes share the same studio LAN.

3. Generate one Peer Key per node and inspect status:
   ```bash
   sudo ffmpeg-gui-quorator token create --alias node1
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

## Docker Deployment

```bash
docker build -f packaging/docker/Dockerfile -t ffmpeg-gui-quorator:latest .
docker run -d --name quorator \
  -p 9443:9443 \
  -v quorator_data:/var/lib/ffmpeg-gui-quorator \
  ffmpeg-gui-quorator:latest
docker exec quorator ffmpeg-gui-quorator token create --alias node1
```

---

## Desktop App Build (Wails v2)

On Debian 13 (Trixie) / Ubuntu 24+, install GTK3 and WebKit2GTK 4.1 development libraries (`libgtk-3-dev`, `libwebkit2gtk-4.1-dev`, `pkg-config`) and Wails v2 CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`), then run:

```bash
make build-desktop
```

(`Makefile` automatically detects `webkit2gtk-4.1` via `pkg-config` and passes `-tags webkit2_41` to `wails build`.)

---

## Running Tests

```bash
make test          # Go unit tests with -race detector
make test-e2e      # Real Python PeerCrypto <-> Go daemon E2E suite (auto & off TLS)
cd frontend && npx tsc --noEmit && npm test && npm run build
```
