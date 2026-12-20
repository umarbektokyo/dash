package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"
)

// BuildContext is what compose builds a container from: a git url, a
// folder, or "" when it runs a ready image.
func BuildContext(c Container) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := composeArgs(c.compose, "config", "--format", "json", c.compose.service)
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).Output()
	if err != nil {
		return "", fmt.Errorf("compose config: %w", err)
	}
	// only the build context is read: the rest holds secrets
	var config struct {
		Services map[string]struct {
			Build *struct{ Context string }
		}
	}
	if err := json.Unmarshal(out, &config); err != nil {
		return "", err
	}
	service, ok := config.Services[c.compose.service]
	if !ok {
		return "", fmt.Errorf("no service %q in the compose file", c.compose.service)
	}
	if service.Build == nil {
		return "", nil
	}
	return service.Build.Context, nil
}
