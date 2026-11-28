package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromptEditorFallback(t *testing.T) {
	bin := t.TempDir()
	write := func(name, script string, mode os.FileMode) string {
		t.Helper()
		path := filepath.Join(bin, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	system := write("system-editor", `echo system > "$1"`, 0700)
	override := write("my editor", `echo override > "$1"`, 0700)
	write("with-args", `[ "$1" = "--wait" ] && echo waited > "$2"`, 0700)
	write("vi", `echo vi > "$1"`, 0700)
	nonExecutable := write("disabled", "exit 1", 0600)
	broken := write("broken", `echo partial > "$1"; exit 1`, 0700)
	missing := filepath.Join(bin, "missing")
	emptyPath := t.TempDir()

	for _, tc := range []struct {
		name, editor, system, path, want string
		wantErr                          bool
	}{
		{"explicit editor", override, system, bin, "override", false},
		{"explicit editor with argument", "with-args --wait", system, bin, "waited", false},
		{"explicit editor missing", missing, system, bin, "draft", true},
		{"system editor", "", system, bin, "system", false},
		{"system editor missing", "", missing, bin, "vi", false},
		{"system editor lacks execute permission", "", nonExecutable, bin, "vi", false},
		{"system editor fails after writing", "", broken, bin, "draft", true},
		{"no editor available", "", missing, emptyPath, "draft", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("EDITOR", tc.editor)
			t.Setenv("PATH", tc.path)
			got, err := editPrompt(t.Context(), "draft", tc.system)
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("got (%q, %v), want draft %q and error %t", got, err, tc.want, tc.wantErr)
			}
			if tc.path == emptyPath && !strings.Contains(err.Error(), "$EDITOR") {
				t.Errorf("missing editor error must explain how to choose one: %v", err)
			}
		})
	}
}
