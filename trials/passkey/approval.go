package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// record is the file of the trial. Everything in it is public.
type record struct {
	Key      publicKey `json:"key"`
	Approval *approval `json:"approval,omitempty"`
}

// publicKey is what the browser returned when the passkey was made.
type publicKey struct {
	CredentialID []byte `json:"credentialId"`
	// SPKI is the key in the usual DER form, from getPublicKey().
	SPKI []byte `json:"spki"`
}

// approval is a text, and what the browser returned when it was signed.
type approval struct {
	Statement         string `json:"statement"`
	ClientDataJSON    []byte `json:"clientDataJSON"`
	AuthenticatorData []byte `json:"authenticatorData"`
	Signature         []byte `json:"signature"`
}

// expected is what the checker is told. It takes none of this from the file.
type expected struct{ origin, rpID, key string }

// Flags in the authenticator data:
// https://www.w3.org/TR/webauthn-3/#authdata-flags
const (
	userPresent    = 1 << 0
	userVerified   = 1 << 2
	backupEligible = 1 << 3
	backedUp       = 1 << 4
)

// fingerprint names a public key.
func (k publicKey) fingerprint() string {
	sum := sha256.Sum256(k.SPKI)
	return hex.EncodeToString(sum[:])
}

// ecdsa returns the key, if it is of the one kind that the trial asks for: ES256.
func (k publicKey) ecdsa() (*ecdsa.PublicKey, error) {
	parsed, err := x509.ParsePKIXPublicKey(k.SPKI)
	if err != nil {
		return nil, fmt.Errorf("the public key cannot be read: %w", err)
	}
	key, ok := parsed.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("the public key is not for ES256, the only permitted algorithm")
	}
	return key, nil
}

// check follows https://www.w3.org/TR/webauthn-3/#sctn-verifying-assertion. It
// returns what the approval shows, or why it is refused.
func (r record) check(want expected) (string, error) {
	if got := r.Key.fingerprint(); got != strings.ToLower(want.key) {
		return "", fmt.Errorf("the key is %s, and not %s", got, want.key)
	}
	key, err := r.Key.ecdsa()
	if err != nil {
		return "", err
	}
	a := r.Approval
	if a == nil {
		return "", errors.New("the file holds a key, but no approval")
	}
	// Otherwise a terminal could show another text than the one that was signed.
	for _, c := range a.Statement {
		if c != '\n' && !unicode.IsPrint(c) {
			return "", fmt.Errorf("the text holds the invisible character %U", c)
		}
	}

	challenge := sha256.Sum256([]byte(a.Statement))
	flags, err := a.verify(key, challenge[:], want)
	if err != nil {
		return "", err
	}
	copies := "no: it stays on one device"
	if flags&backupEligible != 0 {
		copies = "allowed: it can be synced to other devices"
	}
	return fmt.Sprintf(`key:            %s
page:           %s
site name:      %s
user verified:  yes
copies of key:  %s
`, r.Key.fingerprint(), want.origin, want.rpID, copies), nil
}

// verify checks what the browser returned for a challenge. It returns the flags
// that the passkey signed.
func (a *approval) verify(key *ecdsa.PublicKey, challenge []byte, want expected) (byte, error) {
	var client struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
		TopOrigin               *string
	}
	if err := json.Unmarshal(a.ClientDataJSON, &client); err != nil {
		return 0, fmt.Errorf("the browser's data cannot be read: %w", err)
	}
	if client.Type != "webauthn.get" {
		return 0, fmt.Errorf("this is %q, and not the use of a passkey", client.Type)
	}
	if client.Challenge != base64.RawURLEncoding.EncodeToString(challenge) {
		return 0, errors.New("the challenge is not the hash of this text: another text was signed")
	}
	if client.Origin != want.origin {
		return 0, fmt.Errorf("it was signed on a page at %q, and not at %q", client.Origin, want.origin)
	}
	if client.CrossOrigin || client.TopOrigin != nil {
		return 0, errors.New("it was signed inside a page from elsewhere")
	}

	// The site's hash, the flags, and a counter of 4 bytes.
	if len(a.AuthenticatorData) < sha256.Size+5 {
		return 0, errors.New("the passkey's data is too short")
	}
	rp := sha256.Sum256([]byte(want.rpID))
	if !bytes.Equal(a.AuthenticatorData[:sha256.Size], rp[:]) {
		return 0, fmt.Errorf("the passkey is for another site than %q", want.rpID)
	}
	flags := a.AuthenticatorData[sha256.Size]
	if flags&userPresent == 0 {
		return 0, errors.New("the passkey does not say that a person was present")
	}
	if flags&userVerified == 0 {
		return 0, errors.New("the person was not verified by fingerprint, PIN, or password")
	}
	if flags&backupEligible == 0 && flags&backedUp != 0 {
		return 0, errors.New("the passkey says that it is backed up, and that it cannot be")
	}

	client256 := sha256.Sum256(a.ClientDataJSON)
	signed := sha256.Sum256(append(bytes.Clone(a.AuthenticatorData), client256[:]...))
	if !ecdsa.VerifyASN1(key, signed[:], a.Signature) {
		return 0, errors.New("the signature is wrong")
	}
	return flags, nil
}
