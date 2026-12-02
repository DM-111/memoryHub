package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	privateKeyFile = "ed25519.key"
	publicKeyFile  = "ed25519.pub"

	TokenTypeInvite  = "invite"
	TokenTypeReceipt = "receipt"

	InvitePrefix  = "mhub-inv-"
	ReceiptPrefix = "mhub-rcpt-"
)

type InvitePayload struct {
	NetworkID      string    `json:"network_id"`
	InviteID       string    `json:"invite_id"`
	NodeName       string    `json:"node_name"`
	HubNodeID      string    `json:"hub_node_id"`
	HubPublicKey   string    `json:"hub_public_key"`
	HubSyncthingID string    `json:"hub_syncthing_id"`
	HubAddresses   []string  `json:"hub_addresses,omitempty"`
	IssuedAt       time.Time `json:"issued_at"`
	ExpiresAt      time.Time `json:"expires_at"`
}

type ReceiptPayload struct {
	NetworkID       string    `json:"network_id"`
	InviteID        string    `json:"invite_id"`
	NodeID          string    `json:"node_id"`
	NodeName        string    `json:"node_name"`
	NodePublicKey   string    `json:"node_public_key"`
	NodeSyncthingID string    `json:"node_syncthing_id"`
	Spaces          []string  `json:"spaces,omitempty"`
	IssuedAt        time.Time `json:"issued_at"`
}

type Envelope struct {
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	Signature string          `json:"signature"`
}

// RandomHex returns n random bytes encoded as lowercase hex.
func RandomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// EnsureKeyPair loads an existing Ed25519 keypair or generates a new one in keysDir.
func EnsureKeyPair(keysDir string) (ed25519.PublicKey, ed25519.PrivateKey, error) {
	if err := os.MkdirAll(keysDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("create keys dir: %w", err)
	}
	privPath := filepath.Join(keysDir, privateKeyFile)
	pubPath := filepath.Join(keysDir, publicKeyFile)

	if _, err := os.Stat(privPath); err == nil {
		priv, err := LoadPrivateKey(keysDir)
		if err != nil {
			return nil, nil, err
		}
		pub := priv.Public().(ed25519.PublicKey)
		return pub, priv, nil
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate ed25519 key: %w", err)
	}
	if err := os.WriteFile(privPath, []byte(base64.StdEncoding.EncodeToString(priv)+"\n"), 0o600); err != nil {
		return nil, nil, fmt.Errorf("write private key: %w", err)
	}
	if err := os.WriteFile(pubPath, []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0o644); err != nil {
		return nil, nil, fmt.Errorf("write public key: %w", err)
	}
	return pub, priv, nil
}

func LoadPrivateKey(keysDir string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(filepath.Join(keysDir, privateKeyFile))
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("decode private key: %w", err)
	}
	if len(b) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("unexpected private key length %d", len(b))
	}
	return ed25519.PrivateKey(b), nil
}

func EncodePublicKey(pub ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(pub)
}

func DecodePublicKey(encoded string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("unexpected public key length %d", len(b))
	}
	return ed25519.PublicKey(b), nil
}

func signEnvelope(tokenType string, payload any, priv ed25519.PrivateKey) (string, error) {
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal payload: %w", err)
	}
	sig := ed25519.Sign(priv, signingMessage(tokenType, payloadBytes))
	env := Envelope{
		Type:      tokenType,
		Payload:   payloadBytes,
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	envBytes, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("marshal envelope: %w", err)
	}
	prefix := InvitePrefix
	if tokenType == TokenTypeReceipt {
		prefix = ReceiptPrefix
	}
	return prefix + base64.RawURLEncoding.EncodeToString(envBytes), nil
}

func signingMessage(tokenType string, payload []byte) []byte {
	msg := make([]byte, 0, len(tokenType)+1+len(payload))
	msg = append(msg, tokenType...)
	msg = append(msg, ':')
	msg = append(msg, payload...)
	return msg
}

func decodeEnvelope(input string, expectedType string) (*Envelope, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return nil, errors.New("empty token")
	}

	var envBytes []byte
	switch {
	case strings.HasPrefix(s, "{"):
		envBytes = []byte(s)
	case strings.HasPrefix(s, InvitePrefix):
		var err error
		envBytes, err = base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, InvitePrefix))
		if err != nil {
			return nil, fmt.Errorf("decode invite token: %w", err)
		}
	case strings.HasPrefix(s, ReceiptPrefix):
		var err error
		envBytes, err = base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, ReceiptPrefix))
		if err != nil {
			return nil, fmt.Errorf("decode receipt token: %w", err)
		}
	default:
		return nil, errors.New("unrecognized token format")
	}

	var env Envelope
	if err := json.Unmarshal(envBytes, &env); err != nil {
		return nil, fmt.Errorf("parse envelope: %w", err)
	}
	if env.Type != expectedType {
		return nil, fmt.Errorf("expected token type %q, got %q", expectedType, env.Type)
	}
	return &env, nil
}

func SignInvite(payload InvitePayload, priv ed25519.PrivateKey) (string, error) {
	return signEnvelope(TokenTypeInvite, payload, priv)
}

func VerifyInvite(token string, now time.Time) (*InvitePayload, error) {
	env, err := decodeEnvelope(token, TokenTypeInvite)
	if err != nil {
		return nil, err
	}
	var payload InvitePayload
	if err := json.Unmarshal(env.Payload, &payload); err != nil {
		return nil, fmt.Errorf("parse invite payload: %w", err)
	}
	pub, err := DecodePublicKey(payload.HubPublicKey)
	if err != nil {
		return nil, fmt.Errorf("invalid hub public key: %w", err)
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil {
		return nil, fmt.Errorf("decode invite signature: %w", err)
	}
	if !ed25519.Verify(pub, signingMessage(TokenTypeInvite, env.Payload), sig) {
		return nil, errors.New("invite signature verification failed")
	}
	if !payload.ExpiresAt.IsZero() && now.After(payload.ExpiresAt) {
		return nil, fmt.Errorf("invite expired at %s", payload.ExpiresAt.Format(time.RFC3339))
	}
	return &payload, nil
}

func SignReceipt(payload ReceiptPayload, priv ed25519.PrivateKey) (string, error) {
	return signEnvelope(TokenTypeReceipt, payload, priv)
}

func VerifyReceipt(token string) (*ReceiptPayload, error) {
	env, err := decodeEnvelope(token, TokenTypeReceipt)
	if err != nil {
		return nil, err
	}
	var payload ReceiptPayload
	if err := json.Unmarshal(env.Payload, &payload); err != nil {
		return nil, fmt.Errorf("parse receipt payload: %w", err)
	}
	pub, err := DecodePublicKey(payload.NodePublicKey)
	if err != nil {
		return nil, fmt.Errorf("invalid node public key: %w", err)
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil {
		return nil, fmt.Errorf("decode receipt signature: %w", err)
	}
	if !ed25519.Verify(pub, signingMessage(TokenTypeReceipt, env.Payload), sig) {
		return nil, errors.New("receipt signature verification failed")
	}
	return &payload, nil
}
