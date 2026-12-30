// Package passkeytest stands in for a browser and its passkey.
package passkeytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"slices"
	"testing"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/passkey"
)

// Origin is the address of the page that these passkeys are used on.
const Origin = "https://den.example"

// Key is a passkey.
type Key struct {
	t       testing.TB
	private *ecdsa.PrivateKey
}

// New makes a passkey.
func New(t testing.TB) Key {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return Key{t, private}
}

// Public returns the public key as a browser gives it.
func (k Key) Public() []byte {
	k.t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&k.private.PublicKey)
	if err != nil {
		k.t.Fatal(err)
	}
	return der
}

// Use is one use of a passkey, which a test can change before it is signed.
type Use struct {
	Client map[string]any
	// Site is the name that the passkey is for.
	Site  string
	Flags byte
}

// Sign uses the passkey for a statement.
func (k Key) Sign(statement string, changes ...func(*Use)) passkey.Signature {
	k.t.Helper()
	challenge := sha256.Sum256([]byte(statement))
	use := Use{Client: map[string]any{
		"type": "webauthn.get", "challenge": base64.RawURLEncoding.EncodeToString(challenge[:]), "origin": Origin, "crossOrigin": false,
	}, Site: "den.example", Flags: 0b101}
	for _, change := range changes {
		change(&use)
	}
	client, err := json.Marshal(use.Client)
	if err != nil {
		k.t.Fatal(err)
	}
	site, said := sha256.Sum256([]byte(use.Site)), sha256.Sum256(client)
	authenticator := append(site[:], use.Flags, 0, 0, 0, 0)
	signed := sha256.Sum256(slices.Concat(authenticator, said[:]))
	signature, err := ecdsa.SignASN1(rand.Reader, k.private, signed[:])
	if err != nil {
		k.t.Fatal(err)
	}
	return passkey.Signature{ClientData: client, AuthenticatorData: authenticator, Signature: signature}
}

// Yes approves what a question asks.
func (k Key) Yes(id string, question *decisionv1.ApproveRequest) *decisionv1.Approval {
	k.t.Helper()
	s := k.Sign(decision.Statement(id, question))
	return &decisionv1.Approval{
		Response:  &decisionv1.Response{Choice: decision.Yes},
		Signature: &decisionv1.Signature{ClientData: s.ClientData, AuthenticatorData: s.AuthenticatorData, Signature: s.Signature},
	}
}
