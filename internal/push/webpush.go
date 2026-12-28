package push

// Web Push as its standards say: RFC 8291 encrypts a message for one browser, in
// the encoding of RFC 8188, and RFC 8292 (VAPID) says which server sent it.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"time"
)

const (
	recordSize = 4096
	// tokenLife is how long a signature is good for. Push services take up to a day.
	tokenLife = 12 * time.Hour
	// contact tells a push service whom to ask about what arrives.
	contact = "https://github.com/davecarr1024/denden"
)

var base64url = base64.RawURLEncoding

// derive returns a key for one purpose. It fails only for lengths far beyond
// those asked for here.
func derive(secret, salt []byte, purpose string, length int) []byte {
	key, _ := hkdf.Key(sha256.New, secret, salt, purpose, length)
	return key
}

// gcm returns AES-GCM with a key of a length that this package chose.
func gcm(key []byte) cipher.AEAD {
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	return aead
}

// encrypt makes the body of a message that only the browser with the private key
// of to, and with auth, can read.
func encrypt(plaintext []byte, to *ecdh.PublicKey, auth []byte) []byte {
	from, _ := ecdh.P256().GenerateKey(rand.Reader) // It does not fail.
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // Nor does this.
	return encryptWith(plaintext, to, auth, from, salt)
}

// encryptWith is encrypt with the key and the salt that are otherwise new each
// time, so that a test can hold it against the example of the standard.
func encryptWith(plaintext []byte, to *ecdh.PublicKey, auth []byte, from *ecdh.PrivateKey, salt []byte) []byte {
	shared, _ := from.ECDH(to) // Both are points of the same curve.
	sender := from.PublicKey().Bytes()
	input := derive(shared, auth, "WebPush: info\x00"+string(to.Bytes())+string(sender), 32)
	key := derive(input, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce := derive(input, salt, "Content-Encoding: nonce\x00", 12)

	body := append([]byte{}, salt...)
	body = binary.BigEndian.AppendUint32(body, recordSize)
	body = append(body, byte(len(sender)))
	body = append(body, sender...)
	// The 2 marks the last record, which here is the only one.
	return gcm(key).Seal(body, nonce, append(append([]byte{}, plaintext...), 2), nil)
}

// vapid returns the Authorization header of a message to a push service.
func vapid(key *ecdsa.PrivateKey, audience string, now time.Time) string {
	// Neither of these can fail for what is given here.
	claims, _ := json.Marshal(map[string]any{"aud": audience, "exp": now.Add(tokenLife).Unix(), "sub": contact})
	public, _ := key.PublicKey.Bytes()
	signed := base64url.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + base64url.EncodeToString(claims)
	hash := sha256.Sum256([]byte(signed))
	r, s, _ := ecdsa.Sign(rand.Reader, key, hash[:])
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return "vapid t=" + signed + "." + base64url.EncodeToString(signature) + ", k=" + base64url.EncodeToString(public)
}
