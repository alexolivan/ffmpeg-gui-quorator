package crypto

import (
	"strings"
	"testing"
	"time"
)

func TestPythonPeerCryptoVectorCompatibility(t *testing.T) {
	// Real vector emitted by ffmpeg-gui/backend/core/peer_crypto.py
	const (
		tokenID   = "fgp_k_f5ee10e44a43382d"
		secretKey = "a6m94P24EoOR+as4hoo70sa0e1MX0RFVl2FLuai87jk="
		joinTok   = "FGPEER-eyJ2IjoxLCJuYW1lIjoiUXVvcmF0b3ItTGFiIiwiZW5kcG9pbnQiOiJodHRwczovLzEwLjEwLjEwLjUwOjk0NDMiLCJ0b2tlbl9pZCI6ImZncF9rX2Y1ZWUxMGU0NGE0MzM4MmQiLCJzZWNyZXRfa2V5IjoiYTZtOTRQMjRFb09SK2FzNGhvbzcwc2EwZTFNWDBSRlZsMkZMdWFpODdqaz0iLCJyb2xlIjoidm90ZXJfb25seSJ9"
		nonce     = "Sot/Ja3al+xUF+MK"
		ct        = "ZMBHszuwhy0/YMiNvZ4uSsE3Pn4Mti9E3iGxdkyQU5PW7WoCnsJcnKzWQRbCCUgvc7f8wYEH0im3ysw9ErO7fJExs8VO5FA4FC7+1k18Qrucvf9iwveeBLMJjTQlDH4A3x0bp4rjPBkMacKGZHHVY7mBpCcg8Xvaouh7w1qe+YBEip6uE2knb9J3HA4gop1PHn7vMw=="
	)

	parsed, err := ParseJoinToken(joinTok)
	if err != nil {
		t.Fatalf("ParseJoinToken failed: %v", err)
	}
	if parsed.V != 1 || parsed.Name != "Quorator-Lab" || parsed.Endpoint != "https://10.10.10.50:9443" || parsed.TokenID != tokenID || parsed.SecretKey != secretKey || parsed.Role != RoleVoterOnly {
		t.Fatalf("unexpected parsed token: %+v", parsed)
	}

	vectorTime := time.Unix(1766049000, 500000000).UTC()
	dec, err := DecryptPayload(&EncryptedPackage{Nonce: nonce, Ciphertext: ct}, secretKey, vectorTime.Add(5*time.Second), DefaultMaxSkew)
	if err != nil {
		t.Fatalf("DecryptPayload failed on Python vector: %v", err)
	}
	if dec["action"] != "HA_ELECTION_VOTE" || dec["trigger_key"] != "studio_tx" || dec["candidate_node_id"] != "node-1" {
		t.Fatalf("unexpected decrypted payload: %+v", dec)
	}

	// Anti-replay rejection outside ±60s
	if _, err := DecryptPayload(&EncryptedPackage{Nonce: nonce, Ciphertext: ct}, secretKey, vectorTime.Add(65*time.Second), DefaultMaxSkew); err == nil {
		t.Fatal("expected anti-replay error when skew exceeds 60s")
	}
}

func TestGenerateJoinTokenAndEncryptRoundTrip(t *testing.T) {
	tid, sec, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("GenerateKeypair failed: %v", err)
	}
	if !strings.HasPrefix(tid, "fgp_k_") || len(tid) != 22 {
		t.Fatalf("unexpected token_id format: %q", tid)
	}

	tok, err := CreateJoinToken("Witness-A", "https://192.168.1.50:9443/", tid, sec, RoleVoterOnly)
	if err != nil {
		t.Fatalf("CreateJoinToken failed: %v", err)
	}
	parsed, err := ParseJoinToken(tok + "==")
	if err != nil {
		t.Fatalf("ParseJoinToken failed with padding: %v", err)
	}
	if parsed.Endpoint != "https://192.168.1.50:9443" || parsed.Role != RoleVoterOnly {
		t.Fatalf("unexpected parsed token: %+v", parsed)
	}

	now := time.Now().UTC()
	input := map[string]any{"action": "PING"}
	pkg, err := EncryptPayload(input, sec, now)
	if err != nil {
		t.Fatalf("EncryptPayload failed: %v", err)
	}
	if _, mutated := input["timestamp"]; mutated {
		t.Fatal("EncryptPayload must not mutate caller payload map")
	}

	out, err := DecryptPayload(pkg, sec, now.Add(2*time.Second), DefaultMaxSkew)
	if err != nil {
		t.Fatalf("DecryptPayload failed: %v", err)
	}
	if out["action"] != "PING" {
		t.Fatalf("action = %v, want PING", out["action"])
	}

	// Tamper ciphertext
	tampered := &EncryptedPackage{Nonce: pkg.Nonce, Ciphertext: "AAAA" + pkg.Ciphertext[4:]}
	if _, err := DecryptPayload(tampered, sec, now, DefaultMaxSkew); err == nil {
		t.Fatal("expected authentication error on tampered ciphertext")
	}
}
