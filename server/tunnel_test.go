package server

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLinks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	os.WriteFile(path, []byte(`tunnel: abc
ingress:
  - hostname: umarbek.dev
    service: http://website:3000
  - hostname: "vault.umarbek.dev"
    service: http://vault:8080
  - hostname: www.umarbek.dev
    service: http://website:3000
  - service: http_status:404
`), 0o600)
	got := readLinks(path)
	want := map[string][]string{"website": {"https://umarbek.dev", "https://www.umarbek.dev"}, "vault": {"https://vault.umarbek.dev"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}
