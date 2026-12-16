package main

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

const (
	scopeRead  = "read"
	scopeWrite = "write"
	skew       = 30 * time.Second
	maxNonces  = 20000
)

type device struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
	Pub   string `json:"pub"` // base64 SPKI DER, ECDSA P-256 (CryptoKit derRepresentation)
	key   *ecdsa.PublicKey
}

// deviceStore re-reads the file when its mtime changes, so revocation needs no restart.
type deviceStore struct {
	path  string
	mu    sync.Mutex
	mtime time.Time
	byID  map[string]*device
}

func checkPrivate(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s must not be accessible by group/others (chmod 600)", path)
	}
	return nil
}

func loadDevices(path string) ([]device, error) {
	if err := checkPrivate(path); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ds []device
	if err := json.Unmarshal(b, &ds); err != nil {
		return nil, err
	}
	for i := range ds {
		if ds[i].Scope != scopeRead && ds[i].Scope != scopeWrite {
			return nil, fmt.Errorf("device %q: bad scope", ds[i].ID)
		}
		k, err := parsePub(ds[i].Pub)
		if err != nil {
			return nil, fmt.Errorf("device %q: %w", ds[i].ID, err)
		}
		ds[i].key = k
	}
	return ds, nil
}

func parsePub(b64 string) (*ecdsa.PublicKey, error) {
	der, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, err
	}
	pk, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	k, ok := pk.(*ecdsa.PublicKey)
	if !ok || k.Curve.Params().Name != "P-256" {
		return nil, errors.New("key must be ECDSA P-256")
	}
	return k, nil
}

// reset forces a reload on the next lookup, so revocation never waits on mtime resolution.
func (s *deviceStore) reset() {
	s.mu.Lock()
	s.byID = nil
	s.mu.Unlock()
}

func (s *deviceStore) get(id string) *device {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := os.Stat(s.path)
	if err != nil {
		s.byID = nil // fail closed
		return nil
	}
	if st.Mode().Perm()&0o077 != 0 { // chmod doesn't change mtime, so check every time
		s.byID = nil
		return nil
	}
	if !st.ModTime().Equal(s.mtime) || s.byID == nil {
		ds, err := loadDevices(s.path)
		if err != nil {
			s.byID = nil
			return nil
		}
		s.byID = map[string]*device{}
		for i := range ds {
			s.byID[ds[i].ID] = &ds[i]
		}
		s.mtime = st.ModTime()
	}
	return s.byID[id]
}

type nonceCache struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// firstUse returns false on replay or when the cache is saturated (fail closed).
func (n *nonceCache) firstUse(key string, now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.seen == nil {
		n.seen = map[string]time.Time{}
	}
	if len(n.seen) >= maxNonces {
		for k, t := range n.seen {
			if now.After(t) {
				delete(n.seen, k)
			}
		}
		if len(n.seen) >= maxNonces {
			return false
		}
	}
	if _, dup := n.seen[key]; dup {
		return false
	}
	n.seen[key] = now.Add(2 * skew)
	return true
}

// signingString is the exact byte string the phone signs.
func signingString(method, uri, ts, nonce string, body []byte) []byte {
	h := sha256.Sum256(body)
	return []byte("herdr-bridge-v1\n" + method + "\n" + uri + "\n" + ts + "\n" + nonce + "\n" + hex.EncodeToString(h[:]))
}

var errAuth = errors.New("unauthorized")

// authenticate verifies the signed request and returns the device.
func authenticate(r *http.Request, body []byte, ds *deviceStore, nc *nonceCache, now time.Time) (*device, error) {
	id, ts, nonce, sig := r.Header.Get("X-Key-Id"), r.Header.Get("X-Ts"), r.Header.Get("X-Nonce"), r.Header.Get("X-Sig")
	if id == "" || ts == "" || len(nonce) < 16 || len(nonce) > 64 || sig == "" {
		return nil, errAuth
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return nil, errAuth
	}
	if d := now.Sub(time.Unix(t, 0)); d > skew || d < -skew {
		return nil, errAuth
	}
	dev := ds.get(id)
	if dev == nil {
		return nil, errAuth
	}
	raw, err := base64.StdEncoding.DecodeString(sig)
	if err != nil {
		return nil, errAuth
	}
	digest := sha256.Sum256(signingString(r.Method, r.URL.RequestURI(), ts, nonce, body))
	if !ecdsa.VerifyASN1(dev.key, digest[:], raw) {
		return nil, errAuth
	}
	// Burn the nonce only after the signature verified so unauthenticated junk can't fill the cache.
	if !nc.firstUse(id+"|"+nonce, now) {
		return nil, errAuth
	}
	return dev, nil
}
