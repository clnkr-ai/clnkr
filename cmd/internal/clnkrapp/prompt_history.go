package clnkrapp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/clnkr-ai/clnkr/internal/session"
)

type PromptHistory struct {
	path    string
	Entries []string
}

func OpenPromptHistory(cwd string) (PromptHistory, error) {
	dir, err := session.SessionDir(cwd)
	var h PromptHistory
	if err != nil {
		return h, err
	}
	h.path = filepath.Join(dir, "prompt-history")
	data, err := os.ReadFile(h.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return h, err
	}
	// A concurrent append may still be writing the final JSON string. Only
	// read through the last newline. The record separator lets the reader
	// recover later prompts if an earlier append stopped midway.
	complete := data[:bytes.LastIndexByte(data, '\n')+1]
	var recordErr error
	for record := range bytes.SplitSeq(complete, []byte{0x1e}) {
		if len(record) == 0 {
			continue
		}
		var prompt string
		if record[len(record)-1] != '\n' || json.Unmarshal(record, &prompt) != nil {
			recordErr = fmt.Errorf("incomplete or invalid prompt history record in %s", h.path)
			continue
		}
		h.Entries = append(h.Entries, prompt)
	}
	return h, recordErr
}

func (h *PromptHistory) Add(text string) error {
	h.Entries = append(h.Entries, text)
	if h.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(h.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	record, _ := json.Marshal(text)
	_, err = f.Write(append(append([]byte{0x1e}, record...), '\n'))
	return errors.Join(err, f.Close())
}
