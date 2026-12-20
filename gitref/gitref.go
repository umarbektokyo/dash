// Package gitref asks a git server which commit a branch is on, over plain
// https, without git or a clone.
package gitref

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 20 * time.Second}

// Head is the commit a docker build context like
// https://host/repo.git#branch:folder points at.
func Head(context string) (string, error) {
	url, fragment, _ := strings.Cut(context, "#")
	ref, _, _ := strings.Cut(fragment, ":")
	if !strings.HasPrefix(url, "https://") {
		return "", errors.New("only https repos can be watched")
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

// find reads git's ref list: each line is four hex digits of length, then
// "commit name", the first one followed by a zero byte and capabilities
func find(r io.Reader, ref string) (string, error) {
	want := []string{"HEAD"}
	if ref != "" {
		// an annotated tag's commit is the one marked ^{}
		want = []string{"refs/heads/" + ref, "refs/tags/" + ref + "^{}", "refs/tags/" + ref, ref}
	}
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
	for _, name := range want {
		if commit := found[name]; commit != "" {
			return commit, nil
		}
	}
	return "", errors.New("no such branch in the repo")
}
