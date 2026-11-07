package auth

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
)

// passkeys (WebAuthn level 2), the server side, for one person.
// registration stores a public key; login checks a signature made with it.
// attestation is not checked: a new passkey can only be added with the
// one-time setup code or while already logged in.

const (
	flagUserPresent  = 0x01
	flagUserVerified = 0x04
	flagCredential   = 0x40

	AlgES256 = -7   // P-256: Apple, Google, 1Password, most keys
	AlgEdDSA = -8   // Ed25519: some security keys
	AlgRS256 = -257 // RSA: Windows Hello
)

var b64 = base64.RawURLEncoding

// a stored passkey
type Credential struct {
	ID      string `json:"id"` // base64url
	Name    string `json:"name"`
	Alg     int    `json:"alg"`
	Key     []byte `json:"key"` // COSE public key, as the authenticator sent it
	Count   uint32 `json:"count"`
	Created int64  `json:"created"`
	Used    int64  `json:"used"`
}

// what the browser posts back after navigator.credentials.create/get
type Assertion struct {
	ID       string `json:"id"`
	Response struct {
		ClientData  string `json:"clientDataJSON"`
		Attestation string `json:"attestationObject"` // registration
		AuthData    string `json:"authenticatorData"` // login
		Signature   string `json:"signature"`         // login
	} `json:"response"`
}

type authData struct {
	flags  byte
	count  uint32
	credID []byte
	key    []byte // COSE key, registration only
}

// checks clientDataJSON: right ceremony, our challenge, our origin
func checkClientData(raw []byte, kind, challenge, origin string) error {
	var cd struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
	}
	if err := json.Unmarshal(raw, &cd); err != nil {
		return err
	}
	switch {
	case cd.Type != kind:
		return fmt.Errorf("wrong type %q", cd.Type)
	case subtle.ConstantTimeCompare([]byte(cd.Challenge), []byte(challenge)) != 1:
		return errors.New("wrong challenge")
	case cd.Origin != origin:
		return fmt.Errorf("wrong origin %q", cd.Origin)
	case cd.CrossOrigin:
		return errors.New("cross-origin")
	}
	return nil
}

// authenticator data: rp id hash (32) | flags (1) | count (4) | [credential]
func parseAuthData(b []byte, rpID string, withCredential bool) (authData, error) {
	var a authData
	if len(b) < 37 {
		return a, errors.New("short authenticator data")
	}
	if want := sha256.Sum256([]byte(rpID)); !bytes.Equal(b[:32], want[:]) {
		return a, errors.New("wrong rp id")
	}
	a.flags, a.count = b[32], binary.BigEndian.Uint32(b[33:37])
	if a.flags&flagUserPresent == 0 || a.flags&flagUserVerified == 0 {
		return a, errors.New("user not present and verified")
	}
	if !withCredential {
		return a, nil
	}
	// aaguid (16) | id length (2) | id | COSE key
	rest := b[37:]
	if a.flags&flagCredential == 0 || len(rest) < 18 {
		return a, errors.New("no credential")
	}
	n := int(binary.BigEndian.Uint16(rest[16:18]))
	if len(rest) < 18+n {
		return a, errors.New("short credential")
	}
	a.credID = rest[18 : 18+n]
	_, after, err := cbor(rest[18+n:])
	if err != nil {
		return a, err
	}
	a.key = rest[18+n : len(rest)-len(after)]
	return a, nil
}

// turns a COSE key into a Go public key, accepting only what we verify
func publicKey(cose []byte) (crypto.PublicKey, int, error) {
	v, _, err := cbor(cose)
	m, ok := v.(map[any]any)
	if err != nil || !ok {
		return nil, 0, errors.New("bad key")
	}
	num := func(k int64) int64 { n, _ := m[k].(int64); return n }
	bin := func(k int64) []byte { b, _ := m[k].([]byte); return b }

	alg := int(num(3))
	switch {
	case alg == AlgES256 && num(1) == 2 && num(-1) == 1: // EC2, P-256
		x, y := bin(-2), bin(-3)
		if len(x) != 32 || len(y) != 32 {
			return nil, 0, errors.New("bad P-256 key")
		}
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
		if err != nil {
			return nil, 0, err // also refuses points not on the curve
		}
		return pub, alg, nil
	case alg == AlgEdDSA && num(1) == 1 && num(-1) == 6: // OKP, Ed25519
		x := bin(-2)
		if len(x) != ed25519.PublicKeySize {
			return nil, 0, errors.New("bad Ed25519 key")
		}
		return ed25519.PublicKey(x), alg, nil
	case alg == AlgRS256 && num(1) == 3: // RSA
		n, e := bin(-1), bin(-2)
		if len(n) < 256 || len(e) == 0 || len(e) > 4 {
			return nil, 0, errors.New("bad RSA key")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}, alg, nil
	}
	return nil, 0, fmt.Errorf("unsupported key (alg %d)", alg)
}

// the signature covers authenticator data followed by sha256(clientDataJSON)
func verify(cred Credential, auth, clientData, sig []byte) error {
	pub, _, err := publicKey(cred.Key)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(clientData)
	signed := append(append([]byte{}, auth...), hash[:]...)
	digest := sha256.Sum256(signed)

	ok := false
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		ok = ecdsa.VerifyASN1(k, digest[:], sig)
	case ed25519.PublicKey:
		ok = ed25519.Verify(k, signed, sig)
	case *rsa.PublicKey:
		ok = rsa.VerifyPKCS1v15(k, crypto.SHA256, digest[:], sig) == nil
	}
	if !ok {
		return errors.New("bad signature")
	}
	return nil
}

// registration: returns the credential to store
func FinishRegister(a Assertion, challenge, origin, rpID string) (Credential, error) {
	clientData, err1 := b64.DecodeString(a.Response.ClientData)
	attestation, err2 := b64.DecodeString(a.Response.Attestation)
	if err := errors.Join(err1, err2); err != nil {
		return Credential{}, err
	}
	if err := checkClientData(clientData, "webauthn.create", challenge, origin); err != nil {
		return Credential{}, err
	}
	v, _, err := cbor(attestation)
	obj, ok := v.(map[any]any)
	if err != nil || !ok {
		return Credential{}, errors.New("bad attestation object")
	}
	raw, _ := obj["authData"].([]byte)
	auth, err := parseAuthData(raw, rpID, true)
	if err != nil {
		return Credential{}, err
	}
	if b64.EncodeToString(auth.credID) != a.ID {
		return Credential{}, errors.New("credential id mismatch")
	}
	_, alg, err := publicKey(auth.key)
	if err != nil {
		return Credential{}, err
	}
	return Credential{ID: a.ID, Alg: alg, Key: auth.key, Count: auth.count}, nil
}

// login: checks the signature and the counter, returns the new counter
func FinishLogin(a Assertion, cred Credential, challenge, origin, rpID string) (uint32, error) {
	clientData, err1 := b64.DecodeString(a.Response.ClientData)
	auth, err2 := b64.DecodeString(a.Response.AuthData)
	sig, err3 := b64.DecodeString(a.Response.Signature)
	if err := errors.Join(err1, err2, err3); err != nil {
		return 0, err
	}
	if err := checkClientData(clientData, "webauthn.get", challenge, origin); err != nil {
		return 0, err
	}
	parsed, err := parseAuthData(auth, rpID, false)
	if err != nil {
		return 0, err
	}
	if err := verify(cred, auth, clientData, sig); err != nil {
		return 0, err
	}
	// synced passkeys always send 0; a hardware key must count up, or it was cloned
	if (parsed.count != 0 || cred.Count != 0) && parsed.count <= cred.Count {
		return 0, errors.New("signature counter went backwards")
	}
	return parsed.count, nil
}
