// Package authtest is a fake passkey for tests: it registers and logs in
// the way a phone or security key would.
package authtest

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"sort"
	"testing"

	"umarbek.dev/dash/auth"
)

// the address tests pretend dash runs at
const (
	Origin = "https://dash.umarbek.dev"
	RP     = "dash.umarbek.dev"
)

var b64 = base64.RawURLEncoding

// Authenticator holds one key, like one passkey on one device.
type Authenticator struct {
	Count uint32 // the signature counter it reports

	alg    int
	signer crypto.Signer
	id     []byte
}

func New(t testing.TB, alg int) *Authenticator {
	var signer crypto.Signer
	var err error
	switch alg {
	case auth.AlgES256:
		signer, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case auth.AlgEdDSA:
		_, signer, err = ed25519.GenerateKey(rand.Reader)
	case auth.AlgRS256:
		signer, err = rsa.GenerateKey(rand.Reader, 2048)
	}
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	rand.Read(id)
	return &Authenticator{alg: alg, signer: signer, id: id}
}

// Register answers a registration challenge, with the user present and verified.
func (a *Authenticator) Register(challenge string) auth.Assertion {
	var r auth.Assertion
	r.ID = b64.EncodeToString(a.id)
	r.Response.ClientData = b64.EncodeToString(ClientData("webauthn.create", challenge, Origin))
	r.Response.Attestation = b64.EncodeToString(Encode(map[any]any{"fmt": "none", "attStmt": map[any]any{}, "authData": a.AuthData(RP, 0x45, true)}))
	return r
}

// Login answers a login challenge; flags 0x05 means present and verified.
func (a *Authenticator) Login(t testing.TB, challenge, origin, rpID string, flags byte) auth.Assertion {
	cd := ClientData("webauthn.get", challenge, origin)
	data := a.AuthData(rpID, flags, false)
	hash := sha256.Sum256(cd)
	signed := append(append([]byte{}, data...), hash[:]...)

	var sig []byte
	var err error
	if a.alg == auth.AlgEdDSA {
		sig, err = a.signer.Sign(rand.Reader, signed, crypto.Hash(0))
	} else {
		digest := sha256.Sum256(signed)
		sig, err = a.signer.Sign(rand.Reader, digest[:], crypto.SHA256)
	}
	if err != nil {
		t.Fatal(err)
	}
	var r auth.Assertion
	r.ID = b64.EncodeToString(a.id)
	r.Response.ClientData = b64.EncodeToString(cd)
	r.Response.AuthData = b64.EncodeToString(data)
	r.Response.Signature = b64.EncodeToString(sig)
	return r
}

// AuthData is what the authenticator signs: the relying party, flags, the
// counter, and on registration the credential and its public key.
func (a *Authenticator) AuthData(rpID string, flags byte, withCredential bool) []byte {
	hash := sha256.Sum256([]byte(rpID))
	out := append(hash[:], flags)
	out = binary.BigEndian.AppendUint32(out, a.Count)
	if withCredential {
		out = append(out, make([]byte, 16)...) // aaguid
		out = binary.BigEndian.AppendUint16(out, uint16(len(a.id)))
		out = append(append(out, a.id...), a.cose()...)
	}
	return out
}

func (a *Authenticator) cose() []byte {
	switch k := a.signer.Public().(type) {
	case *ecdsa.PublicKey:
		raw, _ := k.Bytes() // 0x04 | x | y
		return Encode(map[any]any{1: 2, 3: auth.AlgES256, -1: 1, -2: raw[1:33], -3: raw[33:]})
	case ed25519.PublicKey:
		return Encode(map[any]any{1: 1, 3: auth.AlgEdDSA, -1: 6, -2: []byte(k)})
	case *rsa.PublicKey:
		return Encode(map[any]any{1: 3, 3: auth.AlgRS256, -1: k.N.Bytes(), -2: big.NewInt(int64(k.E)).Bytes()})
	}
	panic("unreachable")
}

func ClientData(kind, challenge, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": origin})
	return b
}

// Encode is a tiny CBOR encoder, enough to build test input.
func Encode(v any) []byte {
	head := func(major byte, n uint64) []byte {
		switch {
		case n < 24:
			return []byte{major<<5 | byte(n)}
		case n < 1<<8:
			return []byte{major<<5 | 24, byte(n)}
		case n < 1<<16:
			return binary.BigEndian.AppendUint16([]byte{major<<5 | 25}, uint16(n))
		}
		return binary.BigEndian.AppendUint32([]byte{major<<5 | 26}, uint32(n))
	}
	switch x := v.(type) {
	case int:
		if x < 0 {
			return head(1, uint64(-1-x))
		}
		return head(0, uint64(x))
	case []byte:
		return append(head(2, uint64(len(x))), x...)
	case string:
		return append(head(3, uint64(len(x))), x...)
	case map[any]any:
		keys := make([]any, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return bytes.Compare(Encode(keys[i]), Encode(keys[j])) < 0 })
		out := head(5, uint64(len(x)))
		for _, k := range keys {
			out = append(append(out, Encode(k)...), Encode(x[k])...)
		}
		return out
	}
	panic("Encode: unsupported")
}
