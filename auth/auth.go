// Package auth keeps the password login and its sessions.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	SessionLife = 90 * 24 * time.Hour // without a visit; each day's visit starts it again
	MaxFailures = 10                  // per address, per lockout window
	maxTotal    = 100                 // from everywhere together
	lockout     = 15 * time.Minute
)

// everything worth keeping lives in one json file in the data folder
type state struct {
	Epoch  int    `json:"epoch"` // bump to log out everywhere
	Secret string `json:"secret"`
}

// Auth checks the password, signs sessions and locks out guessers.
type Auth struct {
	password [32]byte // hashed, so comparing takes the same time for any guess
	set      bool

	mu       sync.Mutex
	path     string
	state    state
	failures []failure
}

type failure struct {
	at   time.Time
	from string
}

// New loads the session secret from dir, or makes one. An empty password
// means nobody can log in.
func New(dir, password string) (*Auth, error) {
	a := &Auth{path: filepath.Join(dir, "state.json"), password: sha256.Sum256([]byte(password)), set: password != ""}
	data, err := os.ReadFile(a.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &a.state); err != nil {
			return nil, err
		}
	}
	if a.state.Secret == "" {
		b := make([]byte, 32)
		rand.Read(b)
		a.state.Secret = hex.EncodeToString(b)
		if err := a.save(); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// written to a temp file first so a crash never leaves half a file
func (a *Auth) save() error {
	data, err := json.Marshal(a.state)
	if err != nil {
		return err
	}
	if err := os.WriteFile(a.path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(a.path+".tmp", a.path)
}

// Enabled says whether a password is set.
func (a *Auth) Enabled() bool { return a.set }

// Login checks a password from an address. locked means too many wrong
// ones came lately, and then even the right one is refused.
func (a *Auth) Login(password, from string) (ok, locked bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cutoff := time.Now().Add(-lockout)
	recent, mine := a.failures[:0], 0
	for _, f := range a.failures {
		if f.at.After(cutoff) {
			recent = append(recent, f)
			if f.from == from {
				mine++
			}
		}
	}
	a.failures = recent
	if mine >= MaxFailures || len(recent) >= maxTotal {
		return false, true
	}
	got := sha256.Sum256([]byte(password))
	if a.set && subtle.ConstantTimeCompare(got[:], a.password[:]) == 1 {
		return true, false
	}
	a.failures = append(a.failures, failure{time.Now(), from})
	return false, false
}

// sessions: "expiry.epoch.signature", signed with the secret and the
// password, so changing the password ends them all
func (a *Auth) sign(payload string) string {
	m := hmac.New(sha256.New, append([]byte(a.state.Secret), a.password[:]...))
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

// NewSession makes a signed session token and when it expires.
func (a *Auth) NewSession() (string, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	expires := time.Now().Add(SessionLife)
	payload := fmt.Sprintf("%d.%d", expires.Unix(), a.state.Epoch)
	return payload + "." + a.sign(payload), expires
}

// Valid says whether a session token is genuine and current, and whether
// it is over a day old and due for renewing.
func (a *Auth) Valid(token string) (ok, stale bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := strings.LastIndexByte(token, '.')
	if !a.set || i < 0 || !hmac.Equal([]byte(token[i+1:]), []byte(a.sign(token[:i]))) {
		return false, false
	}
	at, epoch, _ := strings.Cut(token[:i], ".")
	expires, err := strconv.ParseInt(at, 10, 64)
	left := time.Until(time.Unix(expires, 0))
	if err != nil || left <= 0 || epoch != strconv.Itoa(a.state.Epoch) {
		return false, false
	}
	return true, left < SessionLife-24*time.Hour
}

// LogoutEverywhere ends every session, on every device.
func (a *Auth) LogoutEverywhere() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state.Epoch++
	return a.save()
}
