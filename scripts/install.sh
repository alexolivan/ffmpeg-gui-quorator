#!/usr/bin/env bash
set -euo pipefail

show_help() {
    cat <<'EOF'
Usage: install.sh [OPTIONS]

Install ffmpeg-gui-quorator headless daemon, CLI, configuration, and systemd service.

Options:
  --system              Install system-wide (/usr/local/bin, /etc/ffmpeg-gui-quorator, systemd system unit)
  --user                Install in user space (~/.local/bin, ~/.config/ffmpeg-gui-quorator, systemd user unit)
  --bind <ip>           RPC bind address (default: 0.0.0.0)
  --port <port>         RPC listening port (default: 9443)
  --tls <mode>          TLS mode: auto | custom | off (default: auto)
  --tls-cert <path>     Custom TLS certificate PEM path (when --tls custom)
  --tls-key <path>      Custom TLS private key PEM path (when --tls custom)
  --name <name>         Witness display name (default: Quorator-Witness)
  --beacon <true|false> Enable LAN UDP beacon on port 59990 (default: true)
  --contenders <urls>   Optional comma-separated ffmpeg-gui URLs for unicast announce
  --force-config        Overwrite an existing quorator.conf (preserved by default)
  -y, --yes             Non-interactive mode (accept defaults / CLI flags)
  -h, --help            Show this help message
EOF
}

MODE=""
ASSUME_YES=false
WITNESS_NAME="Quorator-Witness"
RPC_BIND="0.0.0.0"
RPC_PORT="9443"
TLS_MODE="auto"
TLS_CERT=""
TLS_KEY=""
BEACON_ENABLED="true"
CONTENDERS=""
FORCE_CONFIG=false

NAME_SET=false
BIND_SET=false
PORT_SET=false
TLS_SET=false

while [[ "$#" -gt 0 ]]; do
    case "$1" in
        --system) MODE="system"; shift ;;
        --user) MODE="user"; shift ;;
        --bind) RPC_BIND="$2"; BIND_SET=true; shift 2 ;;
        --port) RPC_PORT="$2"; PORT_SET=true; shift 2 ;;
        --tls) TLS_MODE="$2"; TLS_SET=true; shift 2 ;;
        --tls-cert) TLS_CERT="$2"; shift 2 ;;
        --tls-key) TLS_KEY="$2"; shift 2 ;;
        --name) WITNESS_NAME="$2"; NAME_SET=true; shift 2 ;;
        --beacon) BEACON_ENABLED="${2,,}"; shift 2 ;;
        --contenders) CONTENDERS="$2"; shift 2 ;;
        --force-config) FORCE_CONFIG=true; shift ;;
        -y|--yes) ASSUME_YES=true; shift ;;
        -h|--help) show_help; exit 0 ;;
        *) echo "Unknown parameter: $1" >&2; show_help; exit 1 ;;
    esac
done

if [ -z "$MODE" ]; then
    if [ "${EUID:-$(id -u)}" -eq 0 ]; then
        MODE="system"
    else
        MODE="user"
    fi
fi

if [ "$MODE" = "system" ] && [ "${EUID:-$(id -u)}" -ne 0 ]; then
    echo "Error: --system installation requires root (use sudo)." >&2
    exit 1
fi

PROJ_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_SRC="$PROJ_DIR/build/bin/ffmpeg-gui-quorator"

if [ "$ASSUME_YES" = false ]; then
    echo "================================================================="
    echo "                FFMPEG-GUI-QUORATOR INSTALLER                    "
    echo "================================================================="
    echo "Target Mode: $([ "$MODE" = "system" ] && echo "SYSTEM-WIDE (systemd)" || echo "USER-SPACE (systemd --user)")"
    if [ "$NAME_SET" = false ]; then
        read -rp "Witness name [$WITNESS_NAME]: " input_name || true
        [ -n "${input_name:-}" ] && WITNESS_NAME="$input_name"
    fi
    if [ "$BIND_SET" = false ]; then
        read -rp "RPC bind address [$RPC_BIND]: " input_bind || true
        [ -n "${input_bind:-}" ] && RPC_BIND="$input_bind"
    fi
    if [ "$PORT_SET" = false ]; then
        read -rp "RPC listening port [$RPC_PORT]: " input_port || true
        [ -n "${input_port:-}" ] && RPC_PORT="$input_port"
    fi
    if [ "$TLS_SET" = false ]; then
        read -rp "TLS mode (auto/custom/off) [$TLS_MODE]: " input_tls || true
        [ -n "${input_tls:-}" ] && TLS_MODE="${input_tls,,}"
    fi
    if [ "$TLS_MODE" = "custom" ]; then
        [ -z "$TLS_CERT" ] && read -rp "Custom TLS cert PEM path: " TLS_CERT
        [ -z "$TLS_KEY" ] && read -rp "Custom TLS key PEM path: " TLS_KEY
    fi
    echo "================================================================="
    echo "Summary: name=$WITNESS_NAME bind=$RPC_BIND port=$RPC_PORT tls=$TLS_MODE"
    read -rp "Proceed with installation? [y/N]: " confirm || confirm="n"
    if [[ ! "$confirm" =~ ^[yY]([eE][sS])?$ ]]; then
        echo "Installation cancelled."
        exit 0
    fi
fi

if ! [[ "$RPC_PORT" =~ ^[0-9]+$ ]] || [ "$RPC_PORT" -lt 1 ] || [ "$RPC_PORT" -gt 65535 ]; then
    echo "Error: invalid RPC port '$RPC_PORT' (must be 1..65535)." >&2
    exit 1
fi

case "$TLS_MODE" in
    auto|off) ;;
    custom)
        if [ -z "$TLS_CERT" ] || [ -z "$TLS_KEY" ]; then
            echo "Error: --tls custom requires --tls-cert and --tls-key." >&2
            exit 1
        fi
        ;;
    *)
        echo "Error: invalid TLS mode '$TLS_MODE' (expected auto, custom, or off)." >&2
        exit 1
        ;;
esac

if [ ! -x "$BIN_SRC" ]; then
    if ! command -v go >/dev/null 2>&1; then
        echo "Error: prebuilt binary not found at $BIN_SRC and 'go' is not installed." >&2
        exit 1
    fi
    echo "--> Building static headless binary..."
    (cd "$PROJ_DIR" && CGO_ENABLED=0 go build -o "$BIN_SRC" ./cmd/ffmpeg-gui-quorator)
fi

if [ "$MODE" = "system" ]; then
    BIN_DEST="/usr/local/bin/ffmpeg-gui-quorator"
    CONF_DIR="/etc/ffmpeg-gui-quorator"
    CONF_FILE="$CONF_DIR/quorator.conf"
    DATA_DIR="/var/lib/ffmpeg-gui-quorator"
    CTL_SOCK="/run/ffmpeg-gui-quorator/ctl.sock"
    UNIT_DEST="/etc/systemd/system/ffmpeg-gui-quorator.service"

    if ! id "ffmpeg-gui-quorator" >/dev/null 2>&1; then
        echo "--> Creating dedicated system user: ffmpeg-gui-quorator"
        useradd -r -s /usr/sbin/nologin ffmpeg-gui-quorator
    fi

    install -d -m 0750 "$CONF_DIR" "$DATA_DIR"
    install -m 0755 "$BIN_SRC" "$BIN_DEST"

    WRITE_CONF=true
    if [ -f "$CONF_FILE" ] && [ "$FORCE_CONFIG" = false ]; then
        if [ "$ASSUME_YES" = true ]; then
            echo "--> Preserving existing $CONF_FILE (use --force-config to overwrite)."
            WRITE_CONF=false
        else
            read -rp "Existing $CONF_FILE found. Overwrite? [y/N]: " ow || ow="n"
            [[ ! "$ow" =~ ^[yY]([eE][sS])?$ ]] && WRITE_CONF=false
        fi
    fi

    if [ "$WRITE_CONF" = true ]; then
        cat <<EOF > "$CONF_FILE"
[witness]
name = $WITNESS_NAME

[rpc]
bind = $RPC_BIND
port = $RPC_PORT

[tls]
mode = $TLS_MODE
cert_file = $TLS_CERT
key_file = $TLS_KEY

[storage]
data_dir = $DATA_DIR

[control]
socket = $CTL_SOCK

[logging]
level = info
format = text
file =

[discovery]
beacon_enabled = $BEACON_ENABLED
beacon_port = 59990
beacon_interval_seconds = 5
contenders = $CONTENDERS
EOF
        chmod 0640 "$CONF_FILE"
    fi

    chown -R ffmpeg-gui-quorator:ffmpeg-gui-quorator "$CONF_DIR" "$DATA_DIR"
    install -m 0644 "$PROJ_DIR/packaging/systemd/ffmpeg-gui-quorator.service" "$UNIT_DEST"

    if command -v systemctl >/dev/null 2>&1; then
        systemctl daemon-reload
        systemctl enable --now ffmpeg-gui-quorator.service
    fi
else
    BIN_DEST="$HOME/.local/bin/ffmpeg-gui-quorator"
    CONF_DIR="$HOME/.config/ffmpeg-gui-quorator"
    CONF_FILE="$CONF_DIR/quorator.conf"
    DATA_DIR="$HOME/.local/share/ffmpeg-gui-quorator"
    RUNTIME_DIR="${XDG_RUNTIME_DIR:-/tmp/ffmpeg-gui-quorator-$(id -u)}/ffmpeg-gui-quorator"
    CTL_SOCK="$RUNTIME_DIR/ctl.sock"
    UNIT_DEST="$HOME/.config/systemd/user/ffmpeg-gui-quorator.service"

    install -d -m 0755 "$HOME/.local/bin" "$HOME/.config/systemd/user"
    install -d -m 0750 "$CONF_DIR" "$DATA_DIR" "$RUNTIME_DIR"
    install -m 0755 "$BIN_SRC" "$BIN_DEST"

    WRITE_CONF=true
    if [ -f "$CONF_FILE" ] && [ "$FORCE_CONFIG" = false ]; then
        if [ "$ASSUME_YES" = true ]; then
            echo "--> Preserving existing $CONF_FILE (use --force-config to overwrite)."
            WRITE_CONF=false
        else
            read -rp "Existing $CONF_FILE found. Overwrite? [y/N]: " ow || ow="n"
            [[ ! "$ow" =~ ^[yY]([eE][sS])?$ ]] && WRITE_CONF=false
        fi
    fi

    if [ "$WRITE_CONF" = true ]; then
        cat <<EOF > "$CONF_FILE"
[witness]
name = $WITNESS_NAME

[rpc]
bind = $RPC_BIND
port = $RPC_PORT

[tls]
mode = $TLS_MODE
cert_file = $TLS_CERT
key_file = $TLS_KEY

[storage]
data_dir = $DATA_DIR

[control]
socket = $CTL_SOCK

[logging]
level = info
format = text
file =

[discovery]
beacon_enabled = $BEACON_ENABLED
beacon_port = 59990
beacon_interval_seconds = 5
contenders = $CONTENDERS
EOF
        chmod 0640 "$CONF_FILE"
    fi

    cat <<EOF > "$UNIT_DEST"
[Unit]
Description=FFMPEG-GUI Quorator Quorum Witness Service (User Space)
After=network.target network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=$BIN_DEST serve --config $CONF_FILE
ExecReload=/bin/kill -HUP \$MAINPID
Restart=always
RestartSec=2

[Install]
WantedBy=default.target
EOF

    if command -v systemctl >/dev/null 2>&1; then
        systemctl --user daemon-reload || true
        systemctl --user enable --now ffmpeg-gui-quorator.service || true
    fi
fi

echo ""
echo "================================================================="
echo "ffmpeg-gui-quorator installed successfully ($MODE mode)."
echo "  Binary: $BIN_DEST"
echo "  Config: $CONF_FILE"
echo "  Data:   $DATA_DIR"
echo "  Unit:   $UNIT_DEST"
echo ""
echo "Next step — generate a Join Token for ffmpeg-gui:"
echo "  $BIN_DEST token create --alias node1"
echo "Check live status:"
echo "  $BIN_DEST status"
echo "================================================================="

if [ "$ASSUME_YES" = false ]; then
    read -rp "Generate initial Join Token now? [y/N]: " gen_tok || gen_tok="n"
    if [[ "$gen_tok" =~ ^[yY]([eE][sS])?$ ]]; then
        "$BIN_DEST" token create --config "$CONF_FILE" --alias "Cluster-Main"
    fi
fi
