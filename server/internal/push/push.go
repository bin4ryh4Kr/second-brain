// Package push sends notifications to the user's devices: Web Push to the
// installed web app (RFC 8030/8291/8292, no third-party service besides
// the browser's own push server) and, optionally, an ntfy topic.
package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Subscription is what the browser's PushManager.subscribe() returns.
type Subscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	Device string `json:"device,omitempty"` // shown in Settings
	Added  int64  `json:"added"`
}

// Message is a notification.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Path  string `json:"path,omitempty"` // note to open when tapped
}

type Service struct {
	dir     string // <vault>/.brain
	Subject string // VAPID contact, "mailto:…" or a URL
	HTTP    *http.Client

	mu   sync.Mutex
	key  *ecdsa.PrivateKey
	subs []Subscription
}

type stored struct {
	PrivateKey string         `json:"vapid_private_key"` // base64url scalar
	Subs       []Subscription `json:"subscriptions"`
}

// Open loads (or creates) the VAPID key and subscriptions in dir/push.json.
func Open(dir string) (*Service, error) {
	s := &Service{dir: dir, Subject: "mailto:brain@localhost", HTTP: &http.Client{Timeout: 15 * time.Second}}
	var st stored
	data, err := os.ReadFile(s.file())
	if err == nil {
		if err := json.Unmarshal(data, &st); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if st.PrivateKey != "" {
		d, err := base64.RawURLEncoding.DecodeString(st.PrivateKey)
		if err != nil {
			return nil, err
		}
		if s.key, err = ecdsa.ParseRawPrivateKey(elliptic.P256(), d); err != nil {
			return nil, err
		}
	} else {
		if s.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
			return nil, err
		}
	}
	s.subs = st.Subs
	return s, s.save()
}

func (s *Service) file() string { return filepath.Join(s.dir, "push.json") }

func (s *Service) save() error {
	d, err := s.key.Bytes()
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(stored{PrivateKey: base64.RawURLEncoding.EncodeToString(d), Subs: s.subs}, "", "  ")
	os.MkdirAll(s.dir, 0o755)
	tmp := s.file() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file())
}

// PublicKey is the VAPID application server key for PushManager.subscribe.
func (s *Service) PublicKey() string {
	pub, _ := s.key.PublicKey.Bytes() // uncompressed point, as browsers expect
	return base64.RawURLEncoding.EncodeToString(pub)
}

// Subscribe stores a browser subscription (replacing one with the same endpoint).
func (s *Service) Subscribe(sub Subscription) error {
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("endpoint must be an https URL")
	}
	if _, err := decodeKey(sub.Keys.P256dh, 65); err != nil {
		return fmt.Errorf("p256dh: %w", err)
	}
	if _, err := decodeKey(sub.Keys.Auth, 16); err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sub.Added = time.Now().Unix()
	out := []Subscription{sub}
	for _, x := range s.subs {
		if x.Endpoint != sub.Endpoint {
			out = append(out, x)
		}
	}
	if len(out) > 20 {
		out = out[:20]
	}
	s.subs = out
	return s.save()
}

// Unsubscribe forgets an endpoint.
func (s *Service) Unsubscribe(endpoint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.subs[:0:0]
	for _, x := range s.subs {
		if x.Endpoint != endpoint {
			out = append(out, x)
		}
	}
	s.subs = out
	return s.save()
}

// Devices lists subscriptions without their keys.
func (s *Service) Devices() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, x := range s.subs {
		u, _ := url.Parse(x.Endpoint)
		out = append(out, map[string]any{"device": x.Device, "service": u.Host, "added": x.Added, "endpoint": x.Endpoint})
	}
	return out
}

func decodeKey(s string, n int) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		if b, err = base64.StdEncoding.DecodeString(s); err != nil {
			return nil, err
		}
	}
	if len(b) != n {
		return nil, fmt.Errorf("want %d bytes, got %d", n, len(b))
	}
	return b, nil
}

// Send delivers m to every subscription. Expired subscriptions (404/410)
// are removed.
func (s *Service) Send(ctx context.Context, m Message) {
	payload, _ := json.Marshal(m)
	s.mu.Lock()
	subs := append([]Subscription(nil), s.subs...)
	s.mu.Unlock()
	for _, sub := range subs {
		status, err := s.send(ctx, sub, payload)
		switch {
		case status == http.StatusNotFound || status == http.StatusGone:
			s.Unsubscribe(sub.Endpoint)
		case err != nil:
			log.Printf("push %s: %v", hostOf(sub.Endpoint), err)
		}
	}
}

func hostOf(endpoint string) string {
	u, _ := url.Parse(endpoint)
	if u == nil {
		return "?"
	}
	return u.Host
}

func (s *Service) send(ctx context.Context, sub Subscription, payload []byte) (int, error) {
	body, err := Encrypt(sub, payload)
	if err != nil {
		return 0, err
	}
	jwt, err := s.vapidJWT(sub.Endpoint)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "normal")
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+s.PublicKey())
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return resp.StatusCode, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return resp.StatusCode, nil
}

// vapidJWT signs the RFC 8292 token for the push service's origin.
func (s *Service) vapidJWT(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": s.Subject})
	signing := header + "." + enc.EncodeToString(claims)
	h := sha256.Sum256([]byte(signing))
	r, sv, err := ecdsa.Sign(rand.Reader, s.key, h[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sv.FillBytes(sig[32:])
	return signing + "." + enc.EncodeToString(sig), nil
}

// Encrypt implements RFC 8291 (Message Encryption for Web Push) with the
// aes128gcm content coding of RFC 8188, as a single record.
func Encrypt(sub Subscription, plaintext []byte) ([]byte, error) {
	uaPub, err := decodeKey(sub.Keys.P256dh, 65)
	if err != nil {
		return nil, err
	}
	authSecret, err := decodeKey(sub.Keys.Auth, 16)
	if err != nil {
		return nil, err
	}
	curve := ecdh.P256()
	uaKey, err := curve.NewPublicKey(uaPub)
	if err != nil {
		return nil, err
	}
	asKey, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	asPub := asKey.PublicKey().Bytes()
	shared, err := asKey.ECDH(uaKey)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	// IKM = HKDF(auth_secret, ecdh_secret, "WebPush: info\0" || ua_public || as_public, 32)
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// One record: the plaintext plus the 0x02 "last record" delimiter.
	ct := gcm.Seal(nil, nonce, append(append([]byte(nil), plaintext...), 2), nil)
	var out bytes.Buffer
	out.Write(salt)
	binary.Write(&out, binary.BigEndian, uint32(4096))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(ct)
	return out.Bytes(), nil
}

// Ntfy posts a notification to an ntfy topic URL.
func Ntfy(ctx context.Context, topicURL string, m Message, clickURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, topicURL, strings.NewReader(m.Body))
	if err != nil {
		return err
	}
	req.Header.Set("Title", m.Title)
	req.Header.Set("Tags", "brain")
	if clickURL != "" {
		req.Header.Set("Click", clickURL)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy: %s", resp.Status)
	}
	return nil
}
