package machine

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
)

// SSH is where and as whom the server signs in to a machine.
type SSH struct {
	Host string
	Port int
	User string
	// Key is the private key. No error or log line may hold it.
	Key string
	// HostKey is the key that the owner confirmed, as `<type> <base64>`. No
	// other is accepted. Without one, the connection ends before anything is
	// signed, with a HostKeyError.
	HostKey string
	// Agent names the agent on that machine, in small letters, digits and
	// dashes. Each provider has one of its own there, so the server removes
	// what it does not know.
	Agent string
}

// Dialer opens the Link of a machine that the server signs in to. Its errors
// are in words for the owner.
type Dialer func(ctx context.Context, to SSH) (Link, error)

// Acceptor takes over a request whose token the server has checked, and
// answers with the Link that the agent opened by it. Where it fails it has
// answered the request.
type Acceptor func(w http.ResponseWriter, r *http.Request) (Link, error)

// HostKeyError is a machine that showed a key which the owner has not
// confirmed.
type HostKeyError struct {
	// Offered is the key, as `<type> <base64>`.
	Offered string
}

// Fingerprint is the key's short form, which `ssh-keygen -lf` prints on the
// machine too.
func (e *HostKeyError) Fingerprint() string {
	_, encoded, _ := strings.Cut(e.Offered, " ")
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "a key that cannot be read"
	}
	sum := sha256.Sum256(raw)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

func (e *HostKeyError) Error() string {
	return "the machine showed a host key that is not confirmed"
}
