package gitref

import (
	"fmt"
	"strings"
	"testing"
)

func pkt(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

func TestFind(t *testing.T) {
	list := pkt("# service=git-upload-pack\n") + "0000" +
		pkt("1111 HEAD\x00multi_ack symref=HEAD:refs/heads/main\n") +
		pkt("1111 refs/heads/main\n") + pkt("2222 refs/heads/dev\n") +
		pkt("3333 refs/tags/v1\n") + pkt("4444 refs/tags/v1^{}\n") + "0000"
	for ref, want := range map[string]string{"": "1111", "main": "1111", "dev": "2222", "v1": "4444", "nope": ""} {
		if got, _ := find(strings.NewReader(list), ref); got != want {
			t.Errorf("%q: got %q, want %q", ref, got, want)
		}
	}
}
