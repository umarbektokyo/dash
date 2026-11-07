package auth_test

import (
	"encoding/base64"
	"testing"

	"umarbek.dev/dash/auth"
	"umarbek.dev/dash/auth/authtest"
)

var b64 = base64.RawURLEncoding

func TestPasskeys(t *testing.T) {
	for _, alg := range []int{auth.AlgES256, auth.AlgEdDSA, auth.AlgRS256} {
		dev := authtest.New(t, alg)

		cred, err := auth.FinishRegister(dev.Register("reg-challenge"), "reg-challenge", authtest.Origin, authtest.RP)
		if err != nil {
			t.Fatalf("alg %d: register: %v", alg, err)
		}
		if cred.Alg != alg {
			t.Fatalf("alg %d: stored alg %d", alg, cred.Alg)
		}

		if _, err := auth.FinishLogin(dev.Login(t, "c1", authtest.Origin, authtest.RP, 0x05), cred, "c1", authtest.Origin, authtest.RP); err != nil {
			t.Fatalf("alg %d: login: %v", alg, err)
		}

		// everything an attacker might change has to fail
		bad := map[string]auth.Assertion{
			"other challenge": dev.Login(t, "c2", authtest.Origin, authtest.RP, 0x05),
			"other origin":    dev.Login(t, "c1", "https://evil.example", authtest.RP, 0x05),
			"other rp id":     dev.Login(t, "c1", authtest.Origin, "evil.example", 0x05),
			"not verified":    dev.Login(t, "c1", authtest.Origin, authtest.RP, 0x01),
		}
		tampered := dev.Login(t, "c1", authtest.Origin, authtest.RP, 0x05)
		sig, _ := b64.DecodeString(tampered.Response.Signature)
		sig[len(sig)-1] ^= 1
		tampered.Response.Signature = b64.EncodeToString(sig)
		bad["tampered signature"] = tampered

		other := authtest.New(t, alg)
		bad["someone else's key"] = other.Login(t, "c1", authtest.Origin, authtest.RP, 0x05)

		for name, a := range bad {
			if _, err := auth.FinishLogin(a, cred, "c1", authtest.Origin, authtest.RP); err == nil {
				t.Errorf("alg %d: %s was accepted", alg, name)
			}
		}
	}
}

func TestCounter(t *testing.T) {
	dev := authtest.New(t, auth.AlgES256)
	dev.Count = 5
	cred, err := auth.FinishRegister(dev.Register("r"), "r", authtest.Origin, authtest.RP)
	if err != nil {
		t.Fatal(err)
	}
	dev.Count = 6
	n, err := auth.FinishLogin(dev.Login(t, "c", authtest.Origin, authtest.RP, 0x05), cred, "c", authtest.Origin, authtest.RP)
	if err != nil || n != 6 {
		t.Fatalf("counter up: %d %v", n, err)
	}
	cred.Count = 6
	dev.Count = 6 // a clone replaying the same counter
	if _, err := auth.FinishLogin(dev.Login(t, "c", authtest.Origin, authtest.RP, 0x05), cred, "c", authtest.Origin, authtest.RP); err == nil {
		t.Fatal("counter that didn't go up was accepted")
	}
}

func TestRegisterChecks(t *testing.T) {
	dev := authtest.New(t, auth.AlgES256)
	if _, err := auth.FinishRegister(dev.Register("x"), "y", authtest.Origin, authtest.RP); err == nil {
		t.Error("wrong challenge accepted")
	}
	r := dev.Register("x")
	r.ID = b64.EncodeToString([]byte("someone-else"))
	if _, err := auth.FinishRegister(r, "x", authtest.Origin, authtest.RP); err == nil {
		t.Error("credential id mismatch accepted")
	}
}
