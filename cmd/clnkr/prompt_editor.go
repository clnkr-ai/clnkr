package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func editPrompt(ctx context.Context, draft, systemEditor string) (string, error) {
	f, err := os.CreateTemp("", "clnkr-prompt-*.txt")
	if err != nil {
		return draft, err
	}
	defer os.Remove(f.Name()) //nolint:errcheck
	_, err = f.WriteString(draft + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		return draft, err
	}
	systemPath, _ := exec.LookPath(systemEditor)
	editor := cmp.Or(strings.TrimSpace(os.Getenv("EDITOR")), systemPath, "vi")
	args := []string{editor}
	if _, err := exec.LookPath(editor); err != nil {
		args = strings.Fields(editor)
	}
	cmd := exec.CommandContext(ctx, args[0], append(args[1:], f.Name())...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return draft, fmt.Errorf("%w (set $EDITOR to choose an editor)", err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		return draft, err
	}
	return strings.TrimSuffix(string(data), "\n"), nil
}
