package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// BuildContext is what compose builds a container from: a git url, a
// folder, or "" when it runs a ready image. key is the ssh key file the
// service builds with, if any.
func BuildContext(c Container) (source, key string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := composeArgs(c.compose, "config", "--format", "json", c.compose.service)
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).Output()
	if err != nil {
		return "", "", fmt.Errorf("compose config: %w", err)
	}
	// only the build context and key path are read: the rest holds secrets
	var config struct {
		Services map[string]struct {
			Build *struct {
				Context string
				SSH     []string // "default=/path/to/key"
			}
		}
	}
	if err := json.Unmarshal(out, &config); err != nil {
		return "", "", err
	}
	service, ok := config.Services[c.compose.service]
	if !ok {
		return "", "", fmt.Errorf("no service %q in the compose file", c.compose.service)
	}
	if service.Build == nil {
		return "", "", nil
	}
	for _, s := range service.Build.SSH {
		if path, ok := strings.CutPrefix(s, "default="); ok {
			key = path
		}
	}
	return service.Build.Context, key, nil
}
