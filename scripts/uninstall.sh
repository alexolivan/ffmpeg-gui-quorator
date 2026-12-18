#!/usr/bin/env bash
set -euo pipefail

show_help() {
    cat <<'EOF'
Usage: uninstall.sh [--system | --user] [--purge] [-y | --yes]

Remove ffmpeg-gui-quorator binary and systemd unit.
By default, configuration and state files are preserved unless --purge is given.
EOF
}

MODE=""
PURGE=false
ASSUME_YES=false

while [[ "$#" -gt 0 ]]; do
    case "$1" in
        --system) MODE="system"; shift ;;
        --user) MODE="user"; shift ;;
        --purge) PURGE=true; shift ;;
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
    echo "Error: --system uninstallation requires root (use sudo)." >&2
    exit 1
fi

if [ "$ASSUME_YES" = false ]; then
    read -rp "Uninstall ffmpeg-gui-quorator ($MODE mode, purge=$PURGE)? [y/N]: " confirm || confirm="n"
    if [[ ! "$confirm" =~ ^[yY]([eE][sS])?$ ]]; then
        echo "Cancelled."
        exit 0
    fi
fi

if [ "$MODE" = "system" ]; then
    if command -v systemctl >/dev/null 2>&1; then
        systemctl disable --now ffmpeg-gui-quorator.service >/dev/null 2>&1 || true
    fi
    rm -f /etc/systemd/system/ffmpeg-gui-quorator.service
    rm -f /usr/local/bin/ffmpeg-gui-quorator
    if command -v systemctl >/dev/null 2>&1; then
        systemctl daemon-reload || true
    fi
    if [ "$PURGE" = true ]; then
        rm -rf /etc/ffmpeg-gui-quorator /var/lib/ffmpeg-gui-quorator /run/ffmpeg-gui-quorator /var/log/ffmpeg-gui-quorator
        if id "ffmpeg-gui-quorator" >/dev/null 2>&1; then
            userdel ffmpeg-gui-quorator || true
        fi
    fi
else
    if command -v systemctl >/dev/null 2>&1; then
        systemctl --user disable --now ffmpeg-gui-quorator.service >/dev/null 2>&1 || true
    fi
    rm -f "$HOME/.config/systemd/user/ffmpeg-gui-quorator.service"
    rm -f "$HOME/.local/bin/ffmpeg-gui-quorator"
    if command -v systemctl >/dev/null 2>&1; then
        systemctl --user daemon-reload || true
    fi
    if [ "$PURGE" = true ]; then
        rm -rf "$HOME/.config/ffmpeg-gui-quorator" "$HOME/.local/share/ffmpeg-gui-quorator"
    fi
fi

echo "ffmpeg-gui-quorator uninstalled ($MODE mode, purge=$PURGE)."
