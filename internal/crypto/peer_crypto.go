// Package crypto wraps Go's crypto/aes and crypto/cipher to provide 100% wire compatibility with ffmpeg-gui PeerCrypto.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// TokenPrefix is the required prefix for portable ffmpeg-gui Join Tokens.
	TokenPrefix = "FGPEER-"
	// RoleVoterOnly identifies witness-only peers.
	RoleVoterOnly = "voter_only"
	// RoleMember identifies full cluster member peers.
	RoleMember = "member"
	// DefaultMaxSkew is the anti-replay timestamp tolerance matching PeerCrypto (±60s).
	DefaultMaxSkew = 60 * time.Second
)

// JoinToken represents a parsed FGPEER- join token payload.
type JoinToken struct {
	V         int    `json:"v"`
	Name      string `json:"name"`
	Endpoint  string `json:"endpoint"`
	TokenID   string `json:"token_id"`
	SecretKey string `json:"secret_key"`
	Role      string `json:"role,omitempty"`
}

// EncryptedPackage represents the AES-256-GCM wire envelope exchanged on /api/peer-federation/v1/rpc.
type EncryptedPackage struct {
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// GenerateKeypair generates a unique token ID (fgp_k_<16hex>) and a base64-encoded 256-bit symmetric key.
func GenerateKeypair() (tokenID string, secretKeyB64 string, err error) {
	idBytes := make([]byte, 8)
	if _, err := rand.Read(idBytes); err != nil {
		return "", "", fmt.Errorf("failed generating token id: %w", err)
	}
	keyBytes := make([]byte, 32)
	if _, err := rand.Read(keyBytes); err != nil {
		return "", "", fmt.Errorf("failed generating AES-256 key: %w", err)
	}
	return "fgp_k_" + hex.EncodeToString(idBytes), base64.StdEncoding.EncodeToString(keyBytes), nil
}

// CreateJoinToken serializes witness connection details into an FGPEER-<base64url> string.
func CreateJoinToken(name, endpoint, tokenID, secretKeyB64, role string) (string, error) {
	trimmedName := strings.TrimSpace(name)
	trimmedEndpoint := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	trimmedTokenID := strings.TrimSpace(tokenID)
	trimmedKey := strings.TrimSpace(secretKeyB64)
	trimmedRole := strings.ToLower(strings.TrimSpace(role))
	if trimmedName == "" || trimmedEndpoint == "" || trimmedTokenID == "" || trimmedKey == "" {
		return "", errors.New("join token requires non-empty name, endpoint, token_id, and secret_key")
	}
	if _, err := decodeAES256Key(trimmedKey); err != nil {
		return "", err
	}

	tok := JoinToken{
		V:         1,
		Name:      trimmedName,
		Endpoint:  trimmedEndpoint,
		TokenID:   trimmedTokenID,
		SecretKey: trimmedKey,
		Role:      trimmedRole,
	}
	raw, err := json.Marshal(tok)
	if err != nil {
		return "", err
	}
	return TokenPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

// ParseJoinToken decodes and validates an FGPEER- join token string.
func ParseJoinToken(raw string) (*JoinToken, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, TokenPrefix) {
		return nil, fmt.Errorf("invalid token prefix: expected %q", TokenPrefix)
	}
	b64Part := strings.TrimRight(strings.TrimPrefix(trimmed, TokenPrefix), "=")
	jsonBytes, err := base64.RawURLEncoding.DecodeString(b64Part)
	if err != nil {
		return nil, fmt.Errorf("failed to decode token payload: %w", err)
	}

	var check map[string]any
	if err := json.Unmarshal(jsonBytes, &check); err != nil {
		return nil, fmt.Errorf("failed to parse token json: %w", err)
	}
	for _, field := range []string{"v", "name", "endpoint", "token_id", "secret_key"} {
		if _, ok := check[field]; !ok {
			return nil, fmt.Errorf("missing required token field %q", field)
		}
	}

	var tok JoinToken
	if err := json.Unmarshal(jsonBytes, &tok); err != nil {
		return nil, fmt.Errorf("failed to unmarshal token fields: %w", err)
	}
	if strings.TrimSpace(tok.Role) == "" {
		tok.Role = RoleMember
	} else {
		tok.Role = strings.ToLower(strings.TrimSpace(tok.Role))
	}
	return &tok, nil
}

// EncryptPayload encrypts a payload map with AES-256-GCM (no AAD) and embeds a UTC timestamp.
func EncryptPayload(payload map[string]any, secretKeyB64 string, now time.Time) (*EncryptedPackage, error) {
	rawKey, err := decodeAES256Key(secretKeyB64)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(rawKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}

	envelope := make(map[string]any, len(payload)+1)
	for k, v := range payload {
		envelope[k] = v
	}
	envelope["timestamp"] = float64(now.UTC().UnixNano()) / 1e9

	plainBytes, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}

	sealed := aead.Seal(nil, nonce, plainBytes, nil)
	return &EncryptedPackage{
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
	}, nil
}

// DecryptPayload authenticates and decrypts an AES-256-GCM package and enforces anti-replay timestamp skew.
func DecryptPayload(pkg *EncryptedPackage, secretKeyB64 string, now time.Time, maxSkew time.Duration) (map[string]any, error) {
	if pkg == nil || pkg.Nonce == "" || pkg.Ciphertext == "" {
		return nil, errors.New("invalid encrypted package format: missing nonce or ciphertext")
	}
	rawKey, err := decodeAES256Key(secretKeyB64)
	if err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(pkg.Nonce)
	if err != nil {
		return nil, fmt.Errorf("invalid nonce base64: %w", err)
	}
	if len(nonce) != 12 {
		return nil, fmt.Errorf("invalid nonce length %d: expected 12", len(nonce))
	}
	ctWithTag, err := base64.StdEncoding.DecodeString(pkg.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("invalid ciphertext base64: %w", err)
	}

	block, err := aes.NewCipher(rawKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plainBytes, err := aead.Open(nil, nonce, ctWithTag, nil)
	if err != nil {
		return nil, fmt.Errorf("decryption failed or invalid authentication tag: %w", err)
	}

	var envelope map[string]any
	if err := json.Unmarshal(plainBytes, &envelope); err != nil {
		return nil, fmt.Errorf("invalid decrypted JSON payload: %w", err)
	}

	tsRaw, ok := envelope["timestamp"]
	if !ok {
		return nil, fmt.Errorf("timestamp out of bounds (replay protection): missing timestamp")
	}
	tsFloat, ok := tsRaw.(float64)
	if !ok || math.IsNaN(tsFloat) || math.IsInf(tsFloat, 0) {
		return nil, fmt.Errorf("timestamp out of bounds (replay protection): invalid timestamp")
	}

	nowSec := float64(now.UTC().UnixNano()) / 1e9
	if math.Abs(nowSec-tsFloat) > maxSkew.Seconds() {
		return nil, fmt.Errorf("timestamp out of bounds (replay protection): skew exceeds %.0fs", maxSkew.Seconds())
	}
	return envelope, nil
}

func decodeAES256Key(secretKeyB64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(secretKeyB64))
	if err != nil {
		return nil, fmt.Errorf("invalid secret_key base64: %w", err)
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("invalid secret_key length %d: expected 32 bytes", len(raw))
	}
	return raw, nil
}
