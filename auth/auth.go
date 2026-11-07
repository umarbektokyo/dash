// Package auth keeps the passkeys and the login sessions.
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
	sessionLife   = 12 * time.Hour
	challengeLife = 3 * time.Minute
	MaxFailures   = 10 // per lockout window, across everyone
	lockout       = 15 * time.Minute
)

// everything worth keeping lives in one json file in the data folder
type state struct {
	Credentials []Credential `json:"credentials"`
	Epoch       int          `json:"epoch"` // bump to log out everywhere
	Secret      string       `json:"secret"`
}

// Auth is the passkey store, the sessions and the login lockout.
type Auth struct {
	mu         sync.Mutex
	path       string
	state      state
	setupCode  string               // only while no passkey exists
	challenges map[string]time.Time // single use
	failures   []time.Time
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// New loads the store from dir, or starts one with a setup code.
func New(dir string) (*Auth, error) {
	a := &Auth{path: filepath.Join(dir, "state.json"), challenges: map[string]time.Time{}}
	data, err := os.ReadFile(a.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		a.state.Secret = randomHex(32)
		if err := a.save(); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &a.state); err != nil {
			return nil, err
		}
	}
	if len(a.state.Credentials) == 0 {
		a.setupCode = randomHex(8)
		fmt.Println("no passkeys yet; setup code:", a.setupCode)
	}
	return a, nil
}

// written to a temp file first so a crash never leaves half a file
func (a *Auth) save() error {
	return writeJSON(a.path, a.state)
}

// writes a file whole or not at all: a crash halfway leaves the old one
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "\t")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// sessions: "expiry.epoch.random.signature", signed with the secret
func (a *Auth) sign(payload string) string {
	m := hmac.New(sha256.New, []byte(a.state.Secret))
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

// NewSession makes a signed session token and when it expires.
func (a *Auth) NewSession() (string, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	expires := time.Now().Add(sessionLife)
	payload := fmt.Sprintf("%d.%d.%s", expires.Unix(), a.state.Epoch, randomHex(8))
	return payload + "." + a.sign(payload), expires
}

// Valid says whether a session token is genuine and current.
func (a *Auth) Valid(token string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := strings.LastIndexByte(token, '.')
	if i < 0 || !hmac.Equal([]byte(token[i+1:]), []byte(a.sign(token[:i]))) {
		return false
	}
	parts := strings.Split(token[:i], ".")
	if len(parts) != 3 {
		return false
	}
	expires, err1 := strconv.ParseInt(parts[0], 10, 64)
	epoch, err2 := strconv.Atoi(parts[1])
	return err1 == nil && err2 == nil && time.Now().Unix() < expires && epoch == a.state.Epoch
}

// LogoutEverywhere ends every session, on every device.
func (a *Auth) LogoutEverywhere() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state.Epoch++
	return a.save()
}

// challenges are random, short lived and usable once
func (a *Auth) Challenge() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for c, t := range a.challenges {
		if now.After(t) {
			delete(a.challenges, c)
		}
	}
	if len(a.challenges) > 100 { // someone is farming them
		clear(a.challenges)
	}
	c := b64.EncodeToString([]byte(randomHex(16)))
	a.challenges[c] = now.Add(challengeLife)
	return c
}

// UseChallenge spends a challenge; each works once and only briefly.
func (a *Auth) UseChallenge(c string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.challenges[c]
	delete(a.challenges, c)
	return ok && time.Now().Before(t)
}

// too many failed logins anywhere locks logins for a while
func (a *Auth) LockedOut() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	cutoff := time.Now().Add(-lockout)
	recent := a.failures[:0]
	for _, t := range a.failures {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	a.failures = recent
	return len(recent) >= MaxFailures
}

// Failed counts a failed login towards the lockout.
func (a *Auth) Failed() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.failures = append(a.failures, time.Now())
}

// SetupCode is the one-time code for the first passkey, empty once one exists
func (a *Auth) SetupCode() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.setupCode
}

// NeedsSetup says no passkey exists yet.
func (a *Auth) NeedsSetup() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.setupCode != ""
}

// CheckSetupCode says whether code is the setup code.
func (a *Auth) CheckSetupCode(code string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.setupCode != "" && subtle.ConstantTimeCompare([]byte(code), []byte(a.setupCode)) == 1
}

// Credentials are all the passkeys.
func (a *Auth) Credentials() []Credential {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Credential{}, a.state.Credentials...)
}

// Credential finds a passkey by its id.
func (a *Auth) Credential(id string) (Credential, bool) {
	for _, c := range a.Credentials() {
		if c.ID == id {
			return c, true
		}
	}
	return Credential{}, false
}

// Add saves a new passkey, which closes setup.
func (a *Auth) Add(c Credential) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, existing := range a.state.Credentials {
		if existing.ID == c.ID {
			return errors.New("passkey already added")
		}
	}
	c.Created = time.Now().Unix()
	a.state.Credentials = append(a.state.Credentials, c)
	a.setupCode = "" // the first passkey closes setup for good
	return a.save()
}

// Used records a login with a passkey and its new counter.
func (a *Auth) Used(id string, count uint32) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.state.Credentials {
		if a.state.Credentials[i].ID == id {
			a.state.Credentials[i].Count = count
			a.state.Credentials[i].Used = time.Now().Unix()
		}
	}
	return a.save()
}

// the last passkey can't be removed, or nobody could log in again
func (a *Auth) Remove(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.state.Credentials) <= 1 {
		return errors.New("can't remove the last passkey")
	}
	kept := a.state.Credentials[:0]
	for _, c := range a.state.Credentials {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	a.state.Credentials = kept
	return a.save()
}
