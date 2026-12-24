package machine

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// tokenPrefix marks a token that connects a machine and does nothing else. No
// other door reads it.
const tokenPrefix = "sbm_"

const tokenBytes = 32

// NewToken makes a token that an agent connects with. It names the repository
// and the provider, so that the server finds the record that holds its hash.
func NewToken(repository, provider string) string {
	secret := make([]byte, tokenBytes)
	_, _ = rand.Read(secret) // it never fails (crypto/rand)
	enc := base64.RawURLEncoding
	return tokenPrefix + enc.EncodeToString([]byte(repository)) + "." + enc.EncodeToString([]byte(provider)) + "." + enc.EncodeToString(secret)
}

// ParseToken reads which machine a token names. Only the hash that the record
// holds proves that it is that machine's.
func ParseToken(token string) (repository, provider string, ok bool) {
	rest, ok := strings.CutPrefix(token, tokenPrefix)
	parts := strings.Split(rest, ".")
	if !ok || len(token) > 2048 || len(parts) != 3 {
		return "", "", false
	}
	var read [3][]byte
	for i, part := range parts {
		raw, err := base64.RawURLEncoding.DecodeString(part)
		// The names go into a query, which takes no zero byte. The secret is
		// random and may hold one.
		if err != nil || len(raw) == 0 || i < 2 && strings.ContainsRune(string(raw), 0) {
			return "", "", false
		}
		read[i] = raw
	}
	return string(read[0]), string(read[1]), len(read[2]) == tokenBytes
}

// TokenHash is what the server keeps of a token.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
