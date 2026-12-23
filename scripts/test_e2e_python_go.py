#!/usr/bin/env python3
"""End-to-end interoperability suite: real ffmpeg-gui PeerCrypto (Python) <-> ffmpeg-gui-quorator (Go)."""

import base64
import json
import os
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib3

import requests
from cryptography.hazmat.primitives.ciphers.aead import AESGCM

urllib3.disable_warnings(urllib3.exceptions.InsecureRequestWarning)

REPO_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
SIBLING_BACKEND = os.path.abspath(os.path.join(REPO_ROOT, "..", "ffmpeg-gui", "backend"))
BIN_PATH = os.path.join(REPO_ROOT, "build", "bin", "ffmpeg-gui-quorator")


def load_peer_crypto():
    """Prefer ffmpeg-gui's real PeerCrypto module when sibling repo is present; fallback to identical AESGCM logic."""
    if os.path.isdir(SIBLING_BACKEND):
        sys.path.insert(0, SIBLING_BACKEND)
        try:
            from core.peer_crypto import PeerCrypto  # type: ignore
            return PeerCrypto, "ffmpeg-gui/backend/core/peer_crypto.py"
        except ImportError:
            pass

    class FallbackPeerCrypto:
        TOKEN_PREFIX = "FGPEER-"

        @classmethod
        def parse_join_token(cls, token_str: str):
            s = token_str.strip()
            assert s.startswith(cls.TOKEN_PREFIX), f"Unexpected token prefix: {s}"
            b64 = s[len(cls.TOKEN_PREFIX):]
            rem = len(b64) % 4
            if rem:
                b64 += "=" * (4 - rem)
            return json.loads(base64.urlsafe_b64decode(b64.encode("utf-8")).decode("utf-8"))

        @classmethod
        def encrypt_payload(cls, payload_dict, secret_key_b64: str):
            raw_key = base64.b64decode(secret_key_b64)
            nonce = os.urandom(12)
            env = dict(payload_dict)
            env["timestamp"] = time.time()
            plain = json.dumps(env, separators=(",", ":")).encode("utf-8")
            ct = AESGCM(raw_key).encrypt(nonce, plain, None)
            return {
                "nonce": base64.b64encode(nonce).decode("utf-8"),
                "ciphertext": base64.b64encode(ct).decode("utf-8"),
            }

        @classmethod
        def decrypt_payload(cls, pkg, secret_key_b64: str):
            raw_key = base64.b64decode(secret_key_b64)
            nonce = base64.b64decode(pkg["nonce"])
            ct = base64.b64decode(pkg["ciphertext"])
            plain = AESGCM(raw_key).decrypt(nonce, ct, None)
            env = json.loads(plain.decode("utf-8"))
            assert abs(time.time() - env["timestamp"]) <= 60.0
            return env

    return FallbackPeerCrypto, "builtin-aesgcm-fallback"


def pick_free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def ensure_binary():
    if os.path.isfile(BIN_PATH) and os.access(BIN_PATH, os.X_OK):
        return
    os.makedirs(os.path.dirname(BIN_PATH), exist_ok=True)
    env = dict(os.environ)
    env["CGO_ENABLED"] = "0"
    subprocess.run(
        ["go", "build", "-o", BIN_PATH, "./cmd/ffmpeg-gui-quorator"],
        cwd=REPO_ROOT,
        env=env,
        check=True,
    )


def run_cli(args):
    res = subprocess.run([BIN_PATH] + args, cwd=REPO_ROOT, capture_output=True, text=True, check=True)
    return res.stdout


def rpc_post(peer_crypto, base_url: str, path: str, token_id: str, secret_key: str, payload: dict):
    pkg = peer_crypto.encrypt_payload(payload, secret_key)
    resp = requests.post(
        f"{base_url}{path}",
        json=pkg,
        headers={"X-Peer-Key-ID": token_id, "Content-Type": "application/json"},
        timeout=5,
        verify=False,
    )
    if resp.status_code != 200:
        return resp.status_code, resp.json()
    return 200, peer_crypto.decrypt_payload(resp.json(), secret_key)


def exercise_mode(peer_crypto, tls_mode: str):
    tmp_dir = tempfile.mkdtemp(prefix=f"quorator-e2e-{tls_mode}-")
    port = pick_free_port()
    scheme = "https" if tls_mode == "auto" else "http"
    base_url = f"{scheme}://127.0.0.1:{port}"
    data_dir = os.path.join(tmp_dir, "data")
    sock_path = os.path.join(tmp_dir, "ctl.sock")
    conf_path = os.path.join(tmp_dir, "quorator.conf")

    beacon_port = pick_free_port()
    with open(conf_path, "w", encoding="utf-8") as f:
        f.write(
            f"[witness]\nname = E2E-Witness-{tls_mode}\n\n"
            f"[rpc]\nbind = 127.0.0.1\nport = {port}\n\n"
            f"[tls]\nmode = {tls_mode}\n\n"
            f"[storage]\ndata_dir = {data_dir}\n\n"
            f"[control]\nsocket = {sock_path}\n\n"
            f"[logging]\nlevel = debug\nformat = text\n\n"
            f"[discovery]\nbeacon_enabled = true\nbeacon_port = {beacon_port}\nbeacon_interval_seconds = 10\n"
        )

    proc = subprocess.Popen(
        [BIN_PATH, "serve", "--config", conf_path],
        cwd=REPO_ROOT,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    try:
        # 1. Wait for /healthz
        deadline = time.time() + 10.0
        healthy = False
        while time.time() < deadline:
            if proc.poll() is not None:
                _, stderr = proc.communicate(timeout=2)
                raise RuntimeError(f"daemon exited early ({proc.returncode}): {stderr}")
            try:
                r = requests.get(f"{base_url}/healthz", timeout=1, verify=False)
                if r.status_code == 200 and r.json().get("role") == "voter_only":
                    healthy = True
                    break
            except Exception:
                time.sleep(0.1)
        assert healthy, f"/healthz failed to come up on {base_url}"

        # 2. Issue Join Token via CLI over Unix socket and parse with PeerCrypto
        tok_out = json.loads(
            run_cli(["token", "create", "--config", conf_path, "--socket", sock_path, "--alias", "e2e-node", "--endpoint", base_url, "--json"])
        )
        token_id = tok_out["token"]["token_id"]
        parsed = peer_crypto.parse_join_token(tok_out["join_token"])
        assert parsed["v"] == 1
        assert parsed["role"] == "voter_only"
        assert parsed["token_id"] == token_id
        secret_key = parsed["secret_key"]

        # 3. PING on both /api/peer-federation/v1/rpc and /api/peers/rpc
        for rpc_path in ("/api/peer-federation/v1/rpc", "/api/peers/rpc"):
            code, ping_res = rpc_post(peer_crypto, base_url, rpc_path, token_id, secret_key, {"action": "PING"})
            assert code == 200, f"PING {rpc_path} failed: {code} {ping_res}"
            assert ping_res["protocol_version"] == 2
            assert ping_res["node_role"] == "voter_only"
            witness_uuid = ping_res["ha_node_id"]
            assert len(witness_uuid) == 36

        # 4. HA_ELECTION_VOTE contention A vs B
        code, v1 = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {
            "action": "HA_ELECTION_VOTE",
            "trigger_key": "studio_tx",
            "candidate_node_id": "node-a",
            "candidate_weight": 100,
            "epoch": 1,
            "lease_ttl_seconds": 10,
            "preempt": False,
        })
        assert code == 200 and v1["vote_granted"] is True and v1["reason"] == "LEASE_ACQUIRED", v1

        code, v2 = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {
            "action": "HA_ELECTION_VOTE",
            "trigger_key": "studio_tx",
            "candidate_node_id": "node-b",
            "candidate_weight": 200,
            "epoch": 1,
            "lease_ttl_seconds": 10,
            "preempt": False,
        })
        assert code == 200 and v2["vote_granted"] is False and v2["reason"] == "LEASE_HELD_BY_OTHER" and v2["leader_node_id"] == "node-a", v2

        # 5. Preempt recommendation on renewal
        code, v3 = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {
            "action": "HA_ELECTION_VOTE",
            "trigger_key": "studio_tx",
            "candidate_node_id": "node-a",
            "candidate_weight": 100,
            "epoch": 1,
            "lease_ttl_seconds": 10,
            "preempt": False,
        })
        assert code == 200 and v3["step_down_recommended"] is False, v3

        code, v4 = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {
            "action": "HA_ELECTION_VOTE",
            "trigger_key": "studio_tx",
            "candidate_node_id": "node-a",
            "candidate_weight": 100,
            "epoch": 1,
            "lease_ttl_seconds": 10,
            "preempt": True,
        })
        assert code == 200 and v4["step_down_recommended"] is True, v4

        # 6. HA_ELECTION_STEPDOWN wrong vs leader -> immediate acquisition by B
        code, sd_wrong = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {
            "action": "HA_ELECTION_STEPDOWN",
            "trigger_key": "studio_tx",
            "node_id": "node-b",
            "reason": "manual",
        })
        assert code == 200 and sd_wrong["released"] is False, sd_wrong

        code, sd_ok = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {
            "action": "HA_ELECTION_STEPDOWN",
            "trigger_key": "studio_tx",
            "node_id": "node-a",
            "reason": "preempt",
        })
        assert code == 200 and sd_ok["released"] is True, sd_ok

        code, v5 = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {
            "action": "HA_ELECTION_VOTE",
            "trigger_key": "studio_tx",
            "candidate_node_id": "node-b",
            "candidate_weight": 200,
            "epoch": 2,
            "lease_ttl_seconds": 10,
        })
        assert code == 200 and v5["vote_granted"] is True and v5["reason"] == "LEASE_ACQUIRED", v5

        # 7. HA_ELECTION_STATUS
        code, st_res = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {
            "action": "HA_ELECTION_STATUS",
        })
        assert code == 200 and st_res["leases"]["studio_tx"]["leader_node_id"] == "node-b", st_res

        # 8. Forbidden actions -> 403
        for forbidden in ("HA_SYNC_PUSH", "DISCOVER_SERVICES", "HA_SSL_SYNC", "HA_BUILD_SYNC"):
            code, _ = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {"action": forbidden})
            assert code == 403, f"Expected 403 for {forbidden}, got {code}"

        # 9. CLI status --json via Unix socket
        cli_status = json.loads(run_cli(["status", "--config", conf_path, "--socket", sock_path, "--json"]))
        assert cli_status["leases"][0]["leader_node_id"] == "node-b", cli_status

        # 10. Hot token suspend -> 401 -> activate -> 200
        run_cli(["token", "suspend", "--config", conf_path, "--socket", sock_path, token_id])
        code, _ = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {"action": "PING"})
        assert code == 401, f"Expected 401 after suspend, got {code}"

        run_cli(["token", "activate", "--config", conf_path, "--socket", sock_path, token_id])
        code, _ = rpc_post(peer_crypto, base_url, "/api/peer-federation/v1/rpc", token_id, secret_key, {"action": "PING"})
        assert code == 200, f"Expected 200 after activate, got {code}"

        # 11. CLI lease release
        rel_out = json.loads(run_cli(["lease", "release", "--config", conf_path, "--socket", sock_path, "--json", "studio_tx"]))
        assert rel_out["released"] is True, rel_out

        # 11b. CLI announce + UDP DISCOVER_QUERY beacon verification
        ann_out = json.loads(run_cli(["announce", "--config", conf_path, "--socket", sock_path, "--json"]))
        if ann_out.get("local_ips") != ["127.0.0.1"]:
            assert ann_out["beacon_sent"] is True, ann_out
        else:
            # In isolated loopback-only sandboxes 255.255.255.255 has no route.
            assert ann_out["beacon_sent"] is True or any("unreachable" in e for e in ann_out.get("errors", [])), ann_out

        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as udp_sock:
            udp_sock.settimeout(3.0)
            udp_sock.sendto(b'{"cmd":"DISCOVER_QUERY"}', ("127.0.0.1", beacon_port))
            raw_bcn, _ = udp_sock.recvfrom(4096)
            bcn = json.loads(raw_bcn.decode("utf-8"))
            assert bcn["app"] == "ffmpeg-gui-quorator", bcn
            assert bcn["node_id"] == witness_uuid, bcn
            assert token_id in bcn["token_ids"], bcn
            assert "secret_key" not in raw_bcn.decode("utf-8")

        events = json.loads(run_cli(["events", "--config", conf_path, "--socket", sock_path, "--json"]))
        assert events[0]["event"] == "LEASE_MANUAL_RELEASE", events

        # 12. Clean SIGTERM shutdown
        proc.terminate()
        rc = proc.wait(timeout=5)
        assert rc == 0, f"Expected clean exit 0 on SIGTERM, got {rc}"
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait(timeout=3)
        shutil.rmtree(tmp_dir, ignore_errors=True)


def main():
    ensure_binary()
    peer_crypto, source = load_peer_crypto()
    print(f"[E2E] Using PeerCrypto source: {source}")
    for mode in ("auto", "off"):
        print(f"[E2E] Exercising tls.mode={mode}...")
        exercise_mode(peer_crypto, mode)
        print(f"[E2E] PASS tls.mode={mode}")
    print("[E2E] All Python <-> Go Quorator v1 interoperability tests PASSED.")


if __name__ == "__main__":
    main()
