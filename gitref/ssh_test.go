package gitref

import (
	"os"
	"path/filepath"
	"testing"
)

// a stand-in git on PATH shows what is asked of it, without a server
func TestSSHHead(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$GIT_SSH_COMMAND\" in *\"-i '/k/deploy'\"*) ;; *) exit 1;; esac\n" +
		"printf 'aaa\\tHEAD\\naaa\\trefs/heads/main\\nbbb\\trefs/heads/dev\\n'\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	for context, want := range map[string]string{"git@host:a/b.git#dev": "bbb", "git@host:a/b.git": "aaa"} {
		if got, err := Head(context, "/k/deploy"); err != nil || got != want {
			t.Errorf("%s: %q %v", context, got, err)
		}
	}
	for _, key := range []string{"", "/wrong"} {
		if _, err := Head("git@host:a/b.git#main", key); err == nil {
			t.Errorf("key %q should fail", key)
		}
	}
}
