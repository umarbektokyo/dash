// Package gitref asks a git server which commit a branch is on, without a
// clone: over plain https by itself, over ssh with git.
package gitref

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 20 * time.Second}

// Head is the commit a docker build context like
// https://host/repo.git#branch:folder or git@host:repo.git#branch points at.
// key is the ssh key file for the latter.
func Head(build, key string) (string, error) {
	url, fragment, _ := strings.Cut(build, "#")
	ref, _, _ := strings.Cut(fragment, ":")
	if strings.HasPrefix(url, "git@") || strings.HasPrefix(url, "ssh://") {
		return sshHead(url, ref, key)
	}
	if !strings.HasPrefix(url, "https://") {
		return "", errors.New("only https and ssh repos can be watched")
	}
	resp, err := client.Get(strings.TrimSuffix(url, "/") + "/info/refs?service=git-upload-pack")
	if err != nil {
		return "", errors.New("can't reach the git server")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("can't read the repo (is it private?)")
	}
	return find(io.LimitReader(resp.Body, 4<<20), ref)
}

func sshHead(url, ref, key string) (string, error) {
	if key == "" {
		return "", errors.New("no ssh key in the compose file's build.ssh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-remote", "--", url)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0",
		"GIT_SSH_COMMAND=ssh -o BatchMode=yes -o IdentitiesOnly=yes -i "+quote(key))
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("can't read the repo over ssh (is the key mounted into dash?)")
	}
	found := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if commit, name, ok := strings.Cut(line, "\t"); ok {
			found[name] = commit
		}
	}
	return pick(found, ref)
}

// quote makes s one word for the shell git runs ssh with
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// find reads git's ref list: each line is four hex digits of length, then
// "commit name", the first one followed by a zero byte and capabilities
func find(r io.Reader, ref string) (string, error) {
	found := map[string]string{}
	br := bufio.NewReader(r)
	for {
		head := make([]byte, 4)
		if _, err := io.ReadFull(br, head); err != nil {
			break
		}
		n, err := strconv.ParseUint(string(head), 16, 16)
		if err != nil {
			return "", errors.New("not a git server")
		}
		if n <= 4 {
			continue // a separator
		}
		line := make([]byte, n-4)
		if _, err := io.ReadFull(br, line); err != nil {
			break
		}
		text, _, _ := strings.Cut(strings.TrimSuffix(string(line), "\n"), "\x00")
		if commit, name, ok := strings.Cut(text, " "); ok {
			found[name] = commit
		}
	}
	return pick(found, ref)
}

// pick chooses the commit ref means from a list of ref names
func pick(found map[string]string, ref string) (string, error) {
	want := []string{"HEAD"}
	if ref != "" {
		// an annotated tag's commit is the one marked ^{}
		want = []string{"refs/heads/" + ref, "refs/tags/" + ref + "^{}", "refs/tags/" + ref, ref}
	}
	for _, name := range want {
		if commit := found[name]; commit != "" {
			return commit, nil
		}
	}
	return "", errors.New("no such branch in the repo")
}
