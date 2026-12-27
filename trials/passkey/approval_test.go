package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const origin = "http://localhost:7391"

// passkey stands in for a browser and its passkey, with a key made here.
type passkey struct {
	t   *testing.T
	key *ecdsa.PrivateKey
}

func newPasskey(t *testing.T) passkey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return passkey{t, key}
}

func (p passkey) public() publicKey {
	p.t.Helper()
	return publicKey{CredentialID: []byte("id"), SPKI: spki(p.t, &p.key.PublicKey)}
}

func spki(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// ceremony is one use of the passkey, which a test can change before it is signed.
type ceremony struct {
	client map[string]any
	rpID   string
	flags  byte
}

func (p passkey) sign(statement string, change func(*ceremony)) *approval {
	p.t.Helper()
	challenge := sha256.Sum256([]byte(statement))
	c := ceremony{
		client: map[string]any{
			"type":        "webauthn.get",
			"challenge":   base64.RawURLEncoding.EncodeToString(challenge[:]),
			"origin":      origin,
			"crossOrigin": false,
		},
		rpID:  "localhost",
		flags: userPresent | userVerified,
	}
	if change != nil {
		change(&c)
	}
	client, err := json.Marshal(c.client)
	if err != nil {
		p.t.Fatal(err)
	}
	rp := sha256.Sum256([]byte(c.rpID))
	authenticator := append(rp[:], c.flags, 0, 0, 0, 0)
	clientHash := sha256.Sum256(client)
	digest := sha256.Sum256(slices.Concat(authenticator, clientHash[:]))
	signature, err := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	if err != nil {
		p.t.Fatal(err)
	}
	return &approval{statement, client, authenticator, signature}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	const text = "question: go on?\nanswer: yes"
	for _, test := range []struct {
		name     string
		ceremony func(*ceremony) // before it is signed
		record   func(*record)   // after
		refusal  string          // empty: valid
	}{
		{name: "valid"},
		{name: "changed text", record: func(r *record) { r.Approval.Statement = "question: go on?\nanswer: no" }, refusal: "another text was signed"},
		{name: "invisible character", record: func(r *record) { r.Approval.Statement += "\x1b[2K" }, refusal: "invisible character U+001B"},
		{name: "wrong port", ceremony: func(c *ceremony) { c.client["origin"] = "http://localhost:7392" }, refusal: "signed on a page at"},
		{name: "wrong host", ceremony: func(c *ceremony) { c.client["origin"] = "https://example.org" }, refusal: "signed on a page at"},
		{name: "wrong site name", ceremony: func(c *ceremony) { c.rpID = "example.org" }, refusal: "for another site"},
		{name: "a registration", ceremony: func(c *ceremony) { c.client["type"] = "webauthn.create" }, refusal: "not the use of a passkey"},
		{name: "in a frame", ceremony: func(c *ceremony) { c.client["crossOrigin"] = true }, refusal: "inside a page from elsewhere"},
		{name: "nobody present", ceremony: func(c *ceremony) { c.flags = userVerified }, refusal: "a person was present"},
		{name: "only touched", ceremony: func(c *ceremony) { c.flags = userPresent }, refusal: "not verified by fingerprint"},
		{name: "impossible backup", ceremony: func(c *ceremony) { c.flags |= backedUp }, refusal: "backed up"},
		// Setting the flag afterwards must not help.
		{name: "flag set later", ceremony: func(c *ceremony) { c.flags = userPresent },
			record: func(r *record) { r.Approval.AuthenticatorData[32] |= userVerified }, refusal: "signature is wrong"},
		{name: "broken signature", record: func(r *record) { r.Approval.Signature[len(r.Approval.Signature)-1] ^= 1 }, refusal: "signature is wrong"},
		{name: "no signature", record: func(r *record) { r.Approval.Signature = nil }, refusal: "signature is wrong"},
		{name: "short data", record: func(r *record) { r.Approval.AuthenticatorData = r.Approval.AuthenticatorData[:36] }, refusal: "too short"},
		{name: "unreadable data", record: func(r *record) { r.Approval.ClientDataJSON = []byte("{") }, refusal: "cannot be read"},
		{name: "no approval", record: func(r *record) { r.Approval = nil }, refusal: "no approval"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			p := newPasskey(t)
			r := record{Key: p.public(), Approval: p.sign(text, test.ceremony)}
			if test.record != nil {
				test.record(&r)
			}
			_, err := r.check(expected{origin, "localhost", p.public().fingerprint()})
			wantRefusal(t, err, test.refusal)
		})
	}
}

func wantRefusal(t *testing.T, err error, refusal string) {
	t.Helper()
	if refusal == "" && err != nil || refusal != "" && (err == nil || !strings.Contains(err.Error(), refusal)) {
		t.Errorf("refused with %v, want %q", err, refusal)
	}
}

func TestOnlyTheNamedKeyCounts(t *testing.T) {
	t.Parallel()
	mine, other := newPasskey(t), newPasskey(t)
	want := expected{origin, "localhost", mine.public().fingerprint()}

	// A file is complete and consistent, but by another key.
	forged := record{Key: other.public(), Approval: other.sign("yes", nil)}
	_, err := forged.check(want)
	wantRefusal(t, err, "the key is")

	// It names my key, but another one signed.
	forged.Key = mine.public()
	_, err = forged.check(want)
	wantRefusal(t, err, "signature is wrong")
}

func TestOnlyES256IsPermitted(t *testing.T) {
	t.Parallel()
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for name, key := range map[string][]byte{
		"not for ES256":  spki(t, &p384.PublicKey),
		"only permitted": spki(t, &rsaKey.PublicKey),
		"cannot be read": []byte("no key"),
	} {
		_, err := publicKey{SPKI: key}.ecdsa()
		wantRefusal(t, err, name)
	}
}

// The examples that the W3C publishes were not made by this code. They sign a
// random challenge, so they check everything but the text.
// https://www.w3.org/TR/webauthn-3/#sctn-test-vectors
func TestExamplesOfTheSpecification(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, section, refusal                                        string
		x, y, challenge, authenticatorData, clientDataJSON, signature string
	}{
		{
			name: "valid", section: "16.6", refusal: "",
			x:                 "3b8176b7504489cc593046d7988abb7905a742de6ac2cdc748a873c663e90cb1",
			y:                 "1436d5edc9a75f23999eef9d5950a5c2455514ee1014084720f841a06b828a11",
			challenge:         "ef1deba56dce48f674a447ccf63b9599258ce87648e5c396f2ef0ca1da460e3b",
			authenticatorData: "bfabc37432958b063360d3ad6461c9c4735ae7f8edd46592a5e0f01452b2e4b50d00000000",
			clientDataJSON:    "7b2274797065223a22776562617574686e2e676574222c226368616c6c656e6765223a22377833727057334f53505a307045664d396a75566d53574d36485a4935634f573875384d6f647047446a73222c226f726967696e223a2268747470733a2f2f6578616d706c652e6f7267222c2263726f73734f726967696e223a66616c73657d",
			signature:         "304502203ecef83fb12a0cae7841055f9f87103a99fd14b424194bbf06c4623d3ee6e3fd022100d2ace346db262b1374a6b70faa51f518a42ddca13a4125ce6f5052a75bac9fb6",
		},
		{
			name: "without user verification", section: "16.2", refusal: "not verified by fingerprint",
			x:                 "afefa16f97ca9b2d23eb86ccb64098d20db90856062eb249c33a9b672f26df61",
			y:                 "930a56b87a2fca66334b03458abf879717c12cc68ed73290af2e2664796b9220",
			challenge:         "39c0e7521417ba54d43e8dc95174f423dee9bf3cd804ff6d65c857c9abf4d408",
			authenticatorData: "bfabc37432958b063360d3ad6461c9c4735ae7f8edd46592a5e0f01452b2e4b51900000000",
			clientDataJSON:    "7b2274797065223a22776562617574686e2e676574222c226368616c6c656e6765223a224f63446e55685158756c5455506f334a5558543049393770767a7a59425039745a63685879617630314167222c226f726967696e223a2268747470733a2f2f6578616d706c652e6f7267222c2263726f73734f726967696e223a66616c73657d",
			signature:         "3046022100f50a4e2e4409249c4a853ba361282f09841df4dd4547a13a87780218deffcd380221008480ac0f0b93538174f575bf11a1dd5d78c6e486013f937295ea13653e331e87",
		},
		{
			name: "inside another page", section: "16.5", refusal: "inside a page from elsewhere",
			x:                 "a1c47c1d82da4ebe82cd72207102b380670701993bc35398ae2e5726427fe01d",
			y:                 "86c1080d82987028c7f54ecb1b01185de243b359294a0ed210cd47480f0adc88",
			challenge:         "d54a5c8ca4b62a8e3bb321e3b2bc73856f85a10150db2939ac195739eb1ea066",
			authenticatorData: "bfabc37432958b063360d3ad6461c9c4735ae7f8edd46592a5e0f01452b2e4b50500000000",
			clientDataJSON:    "7b2274797065223a22776562617574686e2e676574222c226368616c6c656e6765223a22315570636a4b53324b6f34377379486a7372787a68572d466f51465132796b3572426c584f6573656f4759222c226f726967696e223a2268747470733a2f2f6578616d706c652e6f7267222c2263726f73734f726967696e223a747275652c22746f704f726967696e223a2268747470733a2f2f6578616d706c652e636f6d222c22657874726144617461223a22636c69656e74446174614a534f4e206d617920626520657874656e6465642077697468206164646974696f6e616c206669656c647320696e20746865206675747572652c207375636820617320746869733a205569466f4a4d56525148444146574669347678557051227d",
			signature:         "3045022100b5a70c81780d5fcc9a4f2ae9caae99058f8accaf58b91fb59329646c28ac6ffc022012e101c165db3c8e9957f0c54dd6ca9b56bc3bd2f280bd2faa6c1d02c6e5c171",
		},
	} {
		t.Run(test.section+" "+test.name, func(t *testing.T) {
			t.Parallel()
			point := slices.Concat([]byte{4}, unhex(t, test.x), unhex(t, test.y))
			key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
			if err != nil {
				t.Fatal(err)
			}
			a := approval{
				ClientDataJSON:    unhex(t, test.clientDataJSON),
				AuthenticatorData: unhex(t, test.authenticatorData),
				Signature:         unhex(t, test.signature),
			}
			want := expected{origin: "https://example.org", rpID: "example.org"}
			_, err = a.verify(key, unhex(t, test.challenge), want)
			wantRefusal(t, err, test.refusal)
			_, err = a.verify(key, bytes.Repeat([]byte{1}, 32), want)
			wantRefusal(t, err, "another text was signed")
		})
	}
}

func unhex(t *testing.T, text string) []byte {
	t.Helper()
	value, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
