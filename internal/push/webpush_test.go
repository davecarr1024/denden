package push

import (
	"crypto/ecdh"
	"testing"
)

// The example of RFC 8291, appendix A, which others can read.
func TestAMessageIsEncryptedAsTheStandardShows(t *testing.T) {
	t.Parallel()
	decode := func(text string) []byte {
		t.Helper()
		decoded, err := base64url.DecodeString(text)
		if err != nil {
			t.Fatal(err)
		}
		return decoded
	}
	from, err := ecdh.P256().NewPrivateKey(decode("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	to, err := ecdh.P256().NewPublicKey(decode("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"))
	if err != nil {
		t.Fatal(err)
	}
	body := encryptWith([]byte("When I grow up, I want to be a watermelon"), to,
		decode("BTBZMqHH6r4Tts7J_aSIgg"), from, decode("DGv6ra1nlYgDCS1FRnbzlw"))
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := base64url.EncodeToString(body); got != want {
		t.Errorf("the body is\n%s\nwant\n%s", got, want)
	}
}
