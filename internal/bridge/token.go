// Package bridge defines the External Agent Protocol (EAP v1): bridge tokens,
// JSON-over-WebSocket control envelopes, catalog/sync payloads, and ephemeral
// event batches shared by Substrate and external harness bridge daemons.
package bridge

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// tokenPrefix marks a token that authenticates an external agent bridge and
// nothing else. No other API surface accepts it.
const tokenPrefix = "sbr_"

const tokenBytes = 32

// NewToken mints a bridge token naming its repository and bridge record id so
// the server can locate the llm/agentbridge holding its SHA-256 hash.
func NewToken(repository, bridgeID string) string {
	secret := make([]byte, tokenBytes)
	_, _ = rand.Read(secret) // crypto/rand.Read never returns an error
	enc := base64.RawURLEncoding
	return tokenPrefix + enc.EncodeToString([]byte(repository)) + "." + enc.EncodeToString([]byte(bridgeID)) + "." + enc.EncodeToString(secret)
}

// ParseToken extracts repository and bridgeID from a bridge token. Only a
// constant-time hash match against the bridge record authenticates it.
func ParseToken(token string) (repository, bridgeID string, ok bool) {
	rest, ok := strings.CutPrefix(token, tokenPrefix)
	parts := strings.Split(rest, ".")
	if !ok || len(token) > 2048 || len(parts) != 3 {
		return "", "", false
	}
	var raw [3][]byte
	for i, part := range parts {
		b, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil || len(b) == 0 || (i < 2 && strings.ContainsRune(string(b), 0)) {
			return "", "", false
		}
		raw[i] = b
	}
	return string(raw[0]), string(raw[1]), len(raw[2]) == tokenBytes
}

// TokenHash returns the SHA-256 hex digest stored in llm/agentbridge.tokenHash.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
