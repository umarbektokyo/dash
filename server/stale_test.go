package server

import (
	"testing"

	"umarbek.dev/dash/docker"
)

// a container behind its tag is flagged only if the registry knows the image
func TestAnnotateStale(t *testing.T) {
	u := &Updates{found: map[string]string{"pulled": docker.UpToDate, "local": docker.BuiltHere}}
	c := []docker.Container{{Name: "a", Image: "pulled", Stale: true}, {Name: "b", Image: "local", Stale: true}}
	annotate(c, nil, u)
	if c[0].Update != docker.UpdateAvailable || c[1].Update != docker.BuiltHere {
		t.Fatalf("%q %q", c[0].Update, c[1].Update)
	}
}
