package auth

import (
	"bytes"
	"strings"
	"testing"
)

func TestCBORRefusesJunk(t *testing.T) {
	for _, junk := range [][]byte{nil, {0xff}, {0x5f}, {0xbf}, {0x9a, 0xff, 0xff, 0xff, 0xff}, {0x5a, 0xff, 0xff, 0xff, 0xff}} {
		if _, _, err := cbor(junk); err == nil {
			t.Errorf("% x accepted", junk)
		}
	}
	deep := bytes.Repeat([]byte{0x81}, 100) // arrays nested 100 deep
	if _, _, err := cbor(append(deep, 0)); err == nil || !strings.Contains(err.Error(), "cbor") {
		t.Error("deep nesting accepted")
	}
}
