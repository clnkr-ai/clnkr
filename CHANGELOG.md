# Changelog

## 0.3.22 (2026-11-29)

- On 64-bit Linux PowerPC, the prompt now honors the terminal's configured control keys. With the default settings, Ctrl-C interrupts, Ctrl-D exits an empty prompt, Ctrl-U clears the line, and Ctrl-W erases a word.

## 0.3.21 (2026-11-28)

- When `$EDITOR` is unset or empty, Ctrl-G now prefers an executable `/usr/bin/editor` over `vi` on `$PATH`.
- Opening clnkr while another session saves a prompt in the same directory no longer produces a false history warning.

## 0.3.20 (2026-11-28)

- On Linux and macOS, use Up/Down or Ctrl-P/Ctrl-N at `clnkr>` to recall prompts from earlier sessions in the same directory. Moving past the newest saved prompt restores your unfinished draft.
- Press Ctrl-G to edit the full prompt in `$EDITOR`. Closing the editor returns the draft to `clnkr>` for review. Press Enter to send it. The transcript stays in ordinary terminal scrollback.

## 0.3.19 (2026-10-31)

- Restart release history for the clnkr CLI.

