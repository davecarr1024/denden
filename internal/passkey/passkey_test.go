package passkey_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/passkey"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
)

func expect(t *testing.T, err error, want string) {
	t.Helper()
	if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, want %q", err, want)
	}
}

func TestOnlyTheOwnersOwnUseOfAPasskeyCounts(t *testing.T) {
	t.Parallel()
	const statement = "Yes to: go on"
	mine, other := passkeytest.New(t), passkeytest.New(t)
	challenge := sha256.Sum256([]byte(statement))
	for name, test := range map[string]struct {
		use  func(*passkeytest.Use)   // before it is signed
		sent func(*passkey.Signature) // after
		want string
	}{
		"valid":             {},
		"another statement": {use: func(u *passkeytest.Use) { u.Client["challenge"] = "b3RoZXI" }, want: "something else"},
		"another port":      {use: func(u *passkeytest.Use) { u.Client["origin"] = passkeytest.Origin + ":8443" }, want: "another page"},
		"another site":      {use: func(u *passkeytest.Use) { u.Site = "example.org" }, want: "another site"},
		"a new passkey":     {use: func(u *passkeytest.Use) { u.Client["type"] = "webauthn.create" }, want: "not the use"},
		"in a frame":        {use: func(u *passkeytest.Use) { u.Client["crossOrigin"] = true }, want: "from elsewhere"},
		"below another":     {use: func(u *passkeytest.Use) { u.Client["topOrigin"] = "https://a.example" }, want: "from elsewhere"},
		"nobody there":      {use: func(u *passkeytest.Use) { u.Flags = 0b100 }, want: "not verified"},
		"only touched":      {use: func(u *passkeytest.Use) { u.Flags = 0b001 }, want: "not verified"},
		"a flag set later": {
			use:  func(u *passkeytest.Use) { u.Flags = 0b001 },
			sent: func(s *passkey.Signature) { s.AuthenticatorData[32] |= 0b100 }, want: "none of the owner's",
		},
		"another signature": {sent: func(s *passkey.Signature) { s.Signature = other.Sign(statement).Signature }, want: "none of the owner's"},
		"no signature":      {sent: func(s *passkey.Signature) { s.Signature = nil }, want: "none of the owner's"},
		"cut short":         {sent: func(s *passkey.Signature) { s.AuthenticatorData = s.AuthenticatorData[:36] }, want: "too short"},
		"not readable":      {sent: func(s *passkey.Signature) { s.ClientData = []byte("{") }, want: "cannot be read"},
	} {
		if test.use == nil {
			test.use = func(*passkeytest.Use) {}
		}
		s := mine.Sign(statement, test.use)
		if test.sent != nil {
			test.sent(&s)
		}
		t.Log(name)
		expect(t, passkey.Verify(s, challenge[:], passkeytest.Origin, [][]byte{passkeytest.New(t).Public(), mine.Public()}), test.want)
	}
	s := mine.Sign(statement)
	expect(t, passkey.Verify(s, challenge[:], passkeytest.Origin, [][]byte{other.Public()}), "none of the owner's")
	expect(t, passkey.Verify(s, challenge[:], passkeytest.Origin, nil), "none of the owner's")
	expect(t, passkey.Verify(s, challenge[:], passkeytest.Origin, [][]byte{[]byte("no key")}), "cannot be read")
	expect(t, passkey.Verify(s, challenge[:], "", [][]byte{mine.Public()}), "own address")
}

func TestOnlyOneKindOfKeyIsPermitted(t *testing.T) {
	t.Parallel()
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []any{&p384.PublicKey, &other.PublicKey} {
		der, err := x509.MarshalPKIXPublicKey(key)
		if err != nil {
			t.Fatal(err)
		}
		_, err = passkey.Key(der)
		expect(t, err, "not for ES256")
	}
}

// The examples that the W3C publishes were not made by this code.
// https://www.w3.org/TR/webauthn-3/#sctn-test-vectors
func TestExamplesOfTheSpecification(t *testing.T) {
	t.Parallel()
	for section, test := range map[string]struct {
		want                                                          string
		x, y, challenge, authenticatorData, clientDataJSON, signature string
	}{
		"16.6": {
			want: "",
			x:    "3b8176b7504489cc593046d7988abb7905a742de6ac2cdc748a873c663e90cb1", y: "1436d5edc9a75f23999eef9d5950a5c2455514ee1014084720f841a06b828a11",
			challenge:         "ef1deba56dce48f674a447ccf63b9599258ce87648e5c396f2ef0ca1da460e3b",
			authenticatorData: "bfabc37432958b063360d3ad6461c9c4735ae7f8edd46592a5e0f01452b2e4b50d00000000",
			clientDataJSON:    "7b2274797065223a22776562617574686e2e676574222c226368616c6c656e6765223a22377833727057334f53505a307045664d396a75566d53574d36485a4935634f573875384d6f647047446a73222c226f726967696e223a2268747470733a2f2f6578616d706c652e6f7267222c2263726f73734f726967696e223a66616c73657d",
			signature:         "304502203ecef83fb12a0cae7841055f9f87103a99fd14b424194bbf06c4623d3ee6e3fd022100d2ace346db262b1374a6b70faa51f518a42ddca13a4125ce6f5052a75bac9fb6",
		},
		"16.2": {
			want: "not verified",
			x:    "afefa16f97ca9b2d23eb86ccb64098d20db90856062eb249c33a9b672f26df61", y: "930a56b87a2fca66334b03458abf879717c12cc68ed73290af2e2664796b9220",
			challenge:         "39c0e7521417ba54d43e8dc95174f423dee9bf3cd804ff6d65c857c9abf4d408",
			authenticatorData: "bfabc37432958b063360d3ad6461c9c4735ae7f8edd46592a5e0f01452b2e4b51900000000",
			clientDataJSON:    "7b2274797065223a22776562617574686e2e676574222c226368616c6c656e6765223a224f63446e55685158756c5455506f334a5558543049393770767a7a59425039745a63685879617630314167222c226f726967696e223a2268747470733a2f2f6578616d706c652e6f7267222c2263726f73734f726967696e223a66616c73657d",
			signature:         "3046022100f50a4e2e4409249c4a853ba361282f09841df4dd4547a13a87780218deffcd380221008480ac0f0b93538174f575bf11a1dd5d78c6e486013f937295ea13653e331e87",
		},
		"16.5": {
			want: "from elsewhere",
			x:    "a1c47c1d82da4ebe82cd72207102b380670701993bc35398ae2e5726427fe01d", y: "86c1080d82987028c7f54ecb1b01185de243b359294a0ed210cd47480f0adc88",
			challenge:         "d54a5c8ca4b62a8e3bb321e3b2bc73856f85a10150db2939ac195739eb1ea066",
			authenticatorData: "bfabc37432958b063360d3ad6461c9c4735ae7f8edd46592a5e0f01452b2e4b50500000000",
			clientDataJSON:    "7b2274797065223a22776562617574686e2e676574222c226368616c6c656e6765223a22315570636a4b53324b6f34377379486a7372787a68572d466f51465132796b3572426c584f6573656f4759222c226f726967696e223a2268747470733a2f2f6578616d706c652e6f7267222c2263726f73734f726967696e223a747275652c22746f704f726967696e223a2268747470733a2f2f6578616d706c652e636f6d222c22657874726144617461223a22636c69656e74446174614a534f4e206d617920626520657874656e6465642077697468206164646974696f6e616c206669656c647320696e20746865206675747572652c207375636820617320746869733a205569466f4a4d56525148444146574669347678557051227d",
			signature:         "3045022100b5a70c81780d5fcc9a4f2ae9caae99058f8accaf58b91fb59329646c28ac6ffc022012e101c165db3c8e9957f0c54dd6ca9b56bc3bd2f280bd2faa6c1d02c6e5c171",
		},
	} {
		point := slices.Concat([]byte{4}, unhex(t, test.x), unhex(t, test.y))
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
		if err != nil {
			t.Fatal(err)
		}
		der, err := x509.MarshalPKIXPublicKey(key)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(section)
		s := passkey.Signature{ClientData: unhex(t, test.clientDataJSON), AuthenticatorData: unhex(t, test.authenticatorData), Signature: unhex(t, test.signature)}
		expect(t, passkey.Verify(s, unhex(t, test.challenge), "https://example.org", [][]byte{der}), test.want)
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
