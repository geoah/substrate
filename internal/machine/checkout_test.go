package machine

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func openSSH(t *testing.T, key crypto.PrivateKey, passphrase string) string {
	t.Helper()
	var block *pem.Block
	var err error
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(key, "invented")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "invented", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(block))
}

func ed25519Key(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func rsaKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestCheckoutCredentialTravels(t *testing.T) {
	ed, long := ed25519Key(t), rsaKey(t, 4096)
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkcs1 := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(long)}))
	// How a program that knows no keys checks the header.
	old := regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	for name, one := range map[string]struct {
		text   string
		public crypto.PublicKey
	}{
		"Ed25519":              {openSSH(t, ed, ""), ed.Public()},
		"without its last end": {strings.TrimSpace(openSSH(t, ed, "")), ed.Public()},
		"with Windows' ends":   {"\r\n" + strings.ReplaceAll(openSSH(t, ed, ""), "\n", "\r\n"), ed.Public()},
		"ECDSA":                {openSSH(t, ec, ""), ec.Public()},
		"RSA":                  {openSSH(t, long, ""), long.Public()},
		"RSA in the old form":  {pkcs1, long.Public()},
	} {
		header, err := EncodeCheckout(one.text)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !IsCheckoutKey(header) || !CheckCheckout(header) || strings.ContainsAny(header, " \r\n") {
			t.Errorf("%s does not travel", name)
		}
		if old.MatchString(header) {
			t.Errorf("%s passes for a token", name)
		}
		signer, err := CheckoutSigner(header)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, err := ssh.NewPublicKey(one.public)
		if err != nil || string(signer.PublicKey().Marshal()) != string(want.Marshal()) {
			t.Errorf("%s became another key: %v", name, err)
		}
		for _, secret := range []string{strings.TrimSpace(one.text), header, strings.TrimPrefix(header, checkoutKeyPrefix)} {
			if !slices.ContainsFunc(CheckoutTexts(one.text, header), func(text string) bool { return strings.TrimSpace(text) == secret }) {
				t.Errorf("%s: something of it may be shown", name)
			}
		}
	}
	const token = "github_pat_an.invented-token"
	header, err := EncodeCheckout(token)
	if err != nil || header != token || IsCheckoutKey(header) || !CheckCheckout(header) {
		t.Errorf("a token travels as %q: %v", header, err)
	}
	if _, err := CheckoutSigner(header); err == nil {
		t.Error("a token is a key")
	}
}

func TestCheckoutCredentialRefusals(t *testing.T) {
	ed := ed25519Key(t)
	signer, err := ssh.NewSignerFromKey(ed)
	if err != nil {
		t.Fatal(err)
	}
	public := string(ssh.MarshalAuthorizedKey(signer.PublicKey()))
	whole := openSSH(t, ed, "")
	lines := strings.Split(whole, "\n")
	spki, err := x509.MarshalPKIXPublicKey(ed.Public())
	if err != nil {
		t.Fatal(err)
	}
	for name, one := range map[string]struct{ text, want string }{
		"the public half":           {public + " me@laptop", "public half"},
		"the public half in PEM":    {string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: spki})), "public half"},
		"a passphrase":              {openSSH(t, ed, "invented words"), "has a passphrase"},
		"a passphrase in PKCS8":     {"-----BEGIN ENCRYPTED PRIVATE KEY-----\nMIIB\n-----END ENCRYPTED PRIVATE KEY-----\n", "has a passphrase"},
		"PuTTY's format":            {"PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\n", "PuTTY"},
		"half of the lines":         {strings.Join(lines[:2], "\n"), "Copy all of it"},
		"without its line breaks":   {strings.ReplaceAll(whole, "\n", " "), "Copy all of it"},
		"an RSA key that is short":  {openSSH(t, rsaKey(t, 1024), ""), "too short"},
		"nothing":                   {"", "neither a GitHub token"},
		"a word":                    {"short", "neither a GitHub token"},
		"a token with a space":      {"an-invented-token and more", "neither a GitHub token"},
		"a token that is too long":  {strings.Repeat("x", maxCheckoutToken+1), "neither a GitHub token"},
		"a header that was written": {checkoutKeyPrefix + "AAAAAAAAAAAAAAAAAAAA", "neither a GitHub token"},
	} {
		header, err := EncodeCheckout(one.text)
		if err == nil || header != "" || !strings.Contains(err.Error(), one.want) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, line := range append(strings.Fields(one.text), lines[1]) {
			if len(line) > 24 && strings.Contains(err.Error(), line) {
				t.Errorf("%s: the refusal repeats what was given", name)
			}
		}
	}
}

func TestCheckoutHeaderRefusals(t *testing.T) {
	good, err := EncodeCheckout(openSSH(t, ed25519Key(t), ""))
	if err != nil {
		t.Fatal(err)
	}
	for name, header := range map[string]string{
		"no key":        checkoutKeyPrefix,
		"no base64":     checkoutKeyPrefix + "???",
		"no PKCS8":      checkoutKeyPrefix + base64.RawURLEncoding.EncodeToString([]byte("an invented key")),
		"cut":           good[:len(good)-6],
		"a second one":  good + "," + good,
		"a space":       good + " ",
		"too long":      good + strings.Repeat("A", maxCheckoutKey),
		"a short token": "short",
	} {
		if CheckCheckout(header) {
			t.Errorf("%s is taken", name)
		}
	}
}
