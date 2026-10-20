package push

import (
	"bytes"
	"context"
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
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// browser plays the user agent: it owns the subscription keys and decrypts
// what the server sends, following RFC 8291 from the receiving side.
type browser struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func newBrowser(t *testing.T) (*browser, Subscription) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{key: k, auth: make([]byte, 16)}
	rand.Read(b.auth)
	var s Subscription
	s.Keys.P256dh = base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	s.Keys.Auth = base64.RawURLEncoding.EncodeToString(b.auth)
	return b, s
}

func (b *browser) decrypt(t *testing.T, body []byte) []byte {
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	asPub, ct := body[21:21+idlen], body[21+idlen:]
	if rs != 4096 || idlen != 65 {
		t.Fatalf("header: rs=%d idlen=%d", rs, idlen)
	}
	pub, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := b.key.ECDH(pub)
	info := append(append([]byte("WebPush: info\x00"), b.key.PublicKey().Bytes()...), asPub...)
	ikm, _ := hkdf.Key(sha256.New, shared, b.auth, string(info), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if pt[len(pt)-1] != 2 {
		t.Fatalf("missing last-record delimiter")
	}
	return pt[:len(pt)-1]
}

func TestEncryptDecrypts(t *testing.T) {
	b, sub := newBrowser(t)
	msg := []byte(`{"title":"Oracle: 3 new notes"}`)
	body, err := Encrypt(sub, msg)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.decrypt(t, body); !bytes.Equal(got, msg) {
		t.Fatalf("got %q", got)
	}
}

func TestSendSignsAndCleansUp(t *testing.T) {
	var got []byte
	var auth string
	status := http.StatusCreated
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		auth = r.Header.Get("Authorization")
		if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
			t.Errorf("headers: %v", r.Header)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()

	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.HTTP = srv.Client()
	b, sub := newBrowser(t)
	sub.Endpoint = srv.URL + "/push/abc"
	if err := s.Subscribe(sub); err != nil {
		t.Fatal(err)
	}
	s.Send(context.Background(), Message{Title: "Hello", Path: "daily/x.md"})
	var m Message
	if err := json.Unmarshal(b.decrypt(t, got), &m); err != nil || m.Title != "Hello" || m.Path != "daily/x.md" {
		t.Fatalf("message: %+v %v", m, err)
	}

	// The VAPID token is an ES256 JWT for the push service's origin, signed
	// with the key the browser was given.
	tok, k, _ := strings.Cut(strings.TrimPrefix(auth, "vapid t="), ", k=")
	if k != s.PublicKey() {
		t.Fatalf("k= %q, want the public key", k)
	}
	parts := strings.Split(tok, ".")
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	if !strings.Contains(string(claims), `"aud":"`+srv.URL+`"`) {
		t.Fatalf("claims: %s", claims)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	h := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(&s.key.PublicKey, h[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("bad JWT signature")
	}

	// The key survives a restart; a gone subscription is dropped.
	s2, _ := Open(s.dir)
	if s2.PublicKey() != s.PublicKey() || len(s2.Devices()) != 1 {
		t.Fatal("state not persisted")
	}
	status = http.StatusGone
	s.Send(context.Background(), Message{Title: "x"})
	if len(s.Devices()) != 0 {
		t.Fatal("expired subscription should be removed")
	}
	if err := s.Subscribe(Subscription{Endpoint: "http://insecure/x"}); err == nil {
		t.Fatal("plain http endpoints must be refused")
	}
}
