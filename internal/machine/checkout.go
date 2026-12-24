package machine

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"
)

// What reads a private repository is a GitHub token or the private half of an
// SSH key, a deploy key of that repository. The owner saves either as the same
// secret, and its form says which it is. Both travel in the header of a
// checkout credential.

const (
	// checkoutKeyPrefix begins a key in that header. No token has a colon, so an
	// agent or a worker that knows no keys refuses the header. It would send
	// the key to GitHub as a password otherwise.
	checkoutKeyPrefix = "ssh-key:"
	maxCheckoutToken  = 4096
	// maxCheckoutKey has room for an RSA key of 8192 bits.
	maxCheckoutKey = 8192
	minRSABits     = 2048
)

var (
	checkoutToken = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	// publicKeyLine is how the public half of an SSH key begins.
	publicKeyLine = regexp.MustCompile(`^(ssh|ecdsa|sk)-[a-z0-9@.-]+[ \t]`)
)

const makeAnother = "Make a new key in Substrate or with `ssh-keygen -t ed25519`"

// EncodeCheckout writes a token or a private SSH key as the value of the
// header. Its errors are for the owner and repeat nothing of the credential.
func EncodeCheckout(credential string) (string, error) {
	text := strings.TrimSpace(credential)
	switch {
	case publicKeyLine.MatchString(text), strings.HasPrefix(text, "-----BEGIN ") && strings.Contains(text, " PUBLIC KEY-----"), strings.HasPrefix(text, "---- BEGIN SSH2 PUBLIC KEY"):
		return "", errors.New("this is the public half of an SSH key, which belongs to GitHub. Save the private half here, which begins with -----BEGIN OPENSSH PRIVATE KEY-----")
	case strings.HasPrefix(text, "PuTTY-User-Key-File"):
		return "", errors.New("this SSH key has PuTTY's own format. Export it as an OpenSSH key, or make a new one")
	case !strings.Contains(text, "-----BEGIN "):
		if !validCheckoutToken(credential) {
			return "", errors.New("this is neither a GitHub token, which has 16 characters or more and no spaces, nor a private SSH key, which begins with -----BEGIN OPENSSH PRIVATE KEY-----")
		}
		return credential, nil
	}
	key, err := parseCheckoutKey(text)
	if err != nil {
		return "", err
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", errors.New("this SSH key cannot be used. " + makeAnother)
	}
	header := checkoutKeyPrefix + base64.RawURLEncoding.EncodeToString(raw)
	if len(header) > maxCheckoutKey {
		return "", errors.New("this SSH key is too long. " + makeAnother)
	}
	if _, err := CheckoutSigner(header); err != nil {
		return "", errKeyType
	}
	return header, nil
}

func parseCheckoutKey(text string) (any, error) {
	if strings.Contains(text, "-----BEGIN ENCRYPTED PRIVATE KEY-----") {
		return nil, errKeyPassphrase
	}
	// The format wants the last line's end, which a form can take away.
	key, err := ssh.ParseRawPrivateKey([]byte(text + "\n"))
	if missing := new(ssh.PassphraseMissingError); errors.As(err, &missing) {
		return nil, errKeyPassphrase
	}
	if err != nil {
		// The parser's own words can quote what it was given.
		return nil, errors.New("this private key cannot be read. Copy all of it, from -----BEGIN to the end of the last line, with its line breaks")
	}
	switch k := key.(type) {
	case *ed25519.PrivateKey:
		return *k, nil
	case ed25519.PrivateKey, *ecdsa.PrivateKey:
		return k, nil
	case *rsa.PrivateKey:
		if k.N.BitLen() < minRSABits {
			return nil, errors.New("this RSA key is too short for GitHub. " + makeAnother)
		}
		return k, nil
	}
	return nil, errKeyType
}

var (
	errKeyType       = errors.New("an SSH key of this type cannot be used here. " + makeAnother)
	errKeyPassphrase = errors.New("this SSH key has a passphrase, which nobody could enter when the repository is fetched. Use a key without one, made for this repository alone")
)

func validCheckoutToken(value string) bool {
	return len(value) >= 16 && len(value) <= maxCheckoutToken && checkoutToken.MatchString(value)
}

// IsCheckoutKey tells whether a value of the header is a key, and no token.
func IsCheckoutKey(header string) bool { return strings.HasPrefix(header, checkoutKeyPrefix) }

// CheckCheckout tells whether an agent can use a value of the header.
func CheckCheckout(header string) bool {
	if IsCheckoutKey(header) {
		_, err := CheckoutSigner(header)
		return err == nil
	}
	return validCheckoutToken(header)
}

// CheckoutSigner is the key in a value of the header. Its error repeats
// nothing of it.
func CheckoutSigner(header string) (ssh.Signer, error) {
	invalid := errors.New("the SSH key of the repository cannot be read")
	encoded, is := strings.CutPrefix(header, checkoutKeyPrefix)
	if !is || len(header) > maxCheckoutKey {
		return nil, invalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil, invalid
	}
	key, err := x509.ParsePKCS8PrivateKey(raw)
	if err != nil {
		return nil, invalid
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return nil, invalid
	}
	return signer, nil
}

// CheckoutTexts lists what must not be shown of a credential whose header
// EncodeCheckout wrote.
func CheckoutTexts(credential, header string) []string {
	return append(Variable{Value: credential, Secret: true}.SecretTexts(), header, strings.TrimPrefix(header, checkoutKeyPrefix))
}
