// Package passkey checks what a browser returns when a person uses a passkey, from public
// data alone. It follows https://www.w3.org/TR/webauthn-3/#sctn-verifying-assertion for the
// one kind of key that Denden's pages ask for, ES256.
package passkey

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
)

// Signature is what the browser returned.
type Signature struct{ ClientData, AuthenticatorData, Signature []byte }

// FromForm reads what the pages' script put into a form.
func FromForm(r *http.Request) (Signature, error) {
	var s Signature
	var failed []error
	for field, to := range map[string]*[]byte{"client_data": &s.ClientData, "authenticator_data": &s.AuthenticatorData, "signature": &s.Signature} {
		read, err := base64.StdEncoding.DecodeString(r.PostFormValue(field))
		if err != nil {
			failed = append(failed, fmt.Errorf("read %s: %w", field, err))
		}
		*to = read
	}
	return s, errors.Join(failed...)
}

// Flags in the authenticator data: https://www.w3.org/TR/webauthn-3/#authdata-flags
const (
	userPresent  = 1 << 0
	userVerified = 1 << 2
)

// Key reads a public key in the form that a browser's getPublicKey gives.
func Key(der []byte) (*ecdsa.PublicKey, error) {
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, errors.New("a public key cannot be read")
	}
	key, ok := parsed.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("a public key is not for ES256")
	}
	return key, nil
}

// Verify checks that the holder of one of the keys was verified, by fingerprint, face, or
// PIN, and signed the challenge on a page of the origin.
func Verify(s Signature, challenge []byte, origin string, keys [][]byte) error {
	site, err := url.Parse(origin)
	if err != nil || site.Hostname() == "" {
		return errors.New("the page's own address is not known")
	}
	var client struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
		TopOrigin               *string
	}
	if json.Unmarshal(s.ClientData, &client) != nil {
		return errors.New("the browser's data cannot be read")
	}
	name := sha256.Sum256([]byte(site.Hostname()))
	switch {
	case client.Type != "webauthn.get":
		return errors.New("this is not the use of a passkey")
	case client.Challenge != base64.RawURLEncoding.EncodeToString(challenge):
		return errors.New("something else was signed")
	case client.Origin != origin:
		return errors.New("it was signed on another page")
	case client.CrossOrigin || client.TopOrigin != nil:
		return errors.New("it was signed inside a page from elsewhere")
	// The site's hash, the flags, and a counter of 4 bytes.
	case len(s.AuthenticatorData) < sha256.Size+5:
		return errors.New("the passkey's data is too short")
	case !bytes.Equal(s.AuthenticatorData[:sha256.Size], name[:]):
		return errors.New("the passkey is for another site")
	case s.AuthenticatorData[sha256.Size]&userPresent == 0 || s.AuthenticatorData[sha256.Size]&userVerified == 0:
		return errors.New("the person was not verified by fingerprint, face, or PIN")
	}
	said := sha256.Sum256(s.ClientData)
	signed := sha256.Sum256(slices.Concat(s.AuthenticatorData, said[:]))
	for _, der := range keys {
		key, err := Key(der)
		if err != nil {
			return err
		}
		if ecdsa.VerifyASN1(key, signed[:], s.Signature) {
			return nil
		}
	}
	return errors.New("none of the owner's passkeys signed it")
}
