package api

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"
)

// Pairing codes let a new device get the API token without typing it or
// scanning a QR code: a signed-in device asks for a 6-digit code (valid 5
// minutes, single use) and the new device trades it for the token.
//
// A 6-digit code is guessable only by brute force, so failed attempts are
// capped: after maxPairFailures wrong codes, every open code is cancelled
// and new ones can't be claimed for a few minutes.

const (
	pairTTL         = 5 * time.Minute
	maxPairFailures = 10
	pairLockout     = 5 * time.Minute
)

type pairing struct {
	mu       sync.Mutex
	codes    map[string]time.Time // code → expiry
	failures int
	locked   time.Time
}

func (p *pairing) start() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.codes == nil {
		p.codes = map[string]time.Time{}
	}
	now := time.Now()
	for c, exp := range p.codes {
		if now.After(exp) {
			delete(p.codes, c)
		}
	}
	p.codes[code] = now.Add(pairTTL)
	return code, nil
}

// claim reports whether code is a live code, using it up.
func (p *pairing) claim(code string) (ok, locked bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if now.Before(p.locked) {
		return false, true
	}
	for c, exp := range p.codes {
		if subtle.ConstantTimeCompare([]byte(c), []byte(code)) == 1 && now.Before(exp) {
			delete(p.codes, c)
			p.failures = 0
			return true, false
		}
	}
	if p.failures++; p.failures >= maxPairFailures {
		p.codes = map[string]time.Time{}
		p.failures = 0
		p.locked = now.Add(pairLockout)
	}
	return false, false
}

// pairStart (signed in) makes a code to show on this device.
func (s *Server) pairStart(w http.ResponseWriter, r *http.Request) {
	code, err := s.pair.start()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "expires_in": int(pairTTL.Seconds())})
}

// pairClaim (no token needed) trades a live code for the API token.
func (s *Server) pairClaim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &in, `{"code": "123456"}`) {
		return
	}
	ok, locked := s.pair.claim(in.Code)
	switch {
	case locked:
		writeErr(w, http.StatusTooManyRequests, "too many wrong codes; wait 5 minutes and make a new code")
	case !ok:
		writeErr(w, http.StatusForbidden, "that code is wrong or expired; make a new one")
	default:
		writeJSON(w, http.StatusOK, map[string]string{"token": s.Token})
	}
}
