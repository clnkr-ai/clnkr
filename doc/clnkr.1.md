% clnkr(1) User Commands

# NAME

clnkr - a minimal coding agent (plain CLI)

# SYNOPSIS

**clnkr** [**-p**|**--prompt** *task*] [**-m**|**--model** *name*] [**--base-url** *url*] [**--provider** *mode*] [**--provider-api** *surface*] [**--act-protocol** *protocol*] [**--effort** *level*] [**--thinking-budget-tokens** *n*] [**--max-output-tokens** *n*] [**--max-steps** *n*] [**--full-send**] [**-c**|**--continue**] [**-l**|**--list-sessions**] [**-S**|**--no-system-prompt**] [**--system-prompt-append** *text*] [**--dump-system-prompt**] [**--load-messages** *file*] [**--event-log** *file*] [**--trajectory** *file*] [**-v**|**--verbose**] [**-V**|**--version**]

# DESCRIPTION

**clnkr** is a minimal coding agent that queries LLMs and executes bash commands using an act protocol. The default protocol is **auto**, which uses provider-native **bash** tool calls when the resolved provider/API supports them and falls back to provider-portable clnkr act JSON otherwise.

In default mode, **clnkr** starts an interactive REPL. With **-p**, it runs a single unattended task and exits. Single-task runs save the project session by default, so later **clnkr --continue** and **clnkr --list-sessions** can see them.

At the main idle conversational prompt, **/compact** summarizes older transcript history while keeping recent context intact for the current working thread.

If a provider rejects a model step because the transcript exceeds the model
context window, clnkr automatically compacts older transcript history, reports
the compacted message counts on stderr, and retries that failed model step
once. The automatic retry uses the same **[compact]** transcript format as
**/compact** and is saved in ordinary project sessions.

**clnkrd** is the stdio JSONL adapter for external tools embedding clnkr
behavior. It is not a daemon framework, service host, or model delegation
mechanism. Inputs such as **/delegate** *task* are ordinary prompt text; the
host does not intercept them.

**clnkr** has no external dependencies beyond the Go standard library.

The agent communicates through JSON turns: **act** (execute one or more `bash.commands[]` entries with `command` and nullable `workdir`), **clarify** (ask the user), and **done** (signal completion).

In **tool-calls** mode, command execution uses provider-native **bash** tool calls. **clarify** and **done** remain text JSON. Explicit **tool-calls** is rejected for OpenAI Chat Completions and OpenAI-compatible endpoints.

By default, **clnkr** asks for approval before each **act** turn in conversational mode. One approval accepts the whole command batch. Approval prompts show each requested command and any explicit workdir override. Pass **--full-send** to execute commands immediately without approval. Single-task mode (**-p**) implies **--full-send** and uses an unattended turn contract that omits **clarify**.

When stderr is a terminal, **clnkr** sends OSC 7501 program status reports with
**app=clnkr**. Reports distinguish running, waiting for approval or clarification,
completion, failure, and cancellation. Completion and failure remain while the
next conversational prompt waits. Completion means the run ended, not that
clnkr independently verified the task. Descriptions are single-line text,
limited to 512 Unicode code points. Redirected stderr, stdout, event logs, and
trajectory files contain no status reports. No terminal support query is sent.

For Anthropic runs, **clnkr** requests Anthropic's native structured output format on every turn. Use **--model** with a model Anthropic documents as supporting structured output.

On OpenAI-compatible backends, the selected model path must support structured outputs. If a backend rejects the resolved OpenAI API surface, **clnkr** returns the provider error. When a proxy or gateway expects a different OpenAI surface, override with **--provider-api** or **CLNKR_PROVIDER_API**.

**clnkr** rejects `gpt-5.2-pro`, `gpt-5.4-pro`, and their dated snapshots even if you force **openai-chat-completions**, because agent turns require structured outputs.

Project-specific instructions are loaded from an **AGENTS.md** file in the current working directory, if present.

# OPTIONS

**-p**, **--prompt** *task*
: Run the given task unattended and exit. Without this flag, clnkr starts in conversational REPL mode. This implies **--full-send** and removes **clarify** from the model turn contract; passing **--full-send=false** with **-p** is rejected.

**-m**, **--model** *name*
: LLM model identifier. Required unless **CLNKR_MODEL** is set.

**--base-url** *url*
: LLM endpoint transport URL. If omitted, clnkr uses the provider default: **https://api.anthropic.com** for **anthropic** or **https://api.openai.com/v1** for **openai**. **CLNKR_BASE_URL** overrides the default when set.

**--provider** *mode*
: Provider adapter semantics: **anthropic** or **openai**. Required unless **CLNKR_PROVIDER** is set.

**--provider-api** *surface*
: OpenAI-only API surface override: **auto**, **openai-chat-completions**, or **openai-responses**. With **provider=openai**, **auto** prefers **openai-responses** for known supported names and other OpenAI-looking model names such as **gpt-***, **o** followed by a digit, **codex**, **codex-***, names ending in **-codex**, and names containing **-codex-**. Names that do not look OpenAI-ish, such as **llama3**, **gemini-2.0-flash**, **orca-***, **olmo-***, **openhermes-***, and **chatgpt-***, stay on **openai-chat-completions**. This flag is rejected for **provider=anthropic**.

**--act-protocol** *protocol*
: Command proposal mode: **auto**, **clnkr-inline**, or **tool-calls**. The default is **auto**, which uses provider-native **bash** tool calls when the resolved provider/API supports them and falls back to **clnkr-inline** otherwise. **clnkr-inline** accepts provider-portable clnkr act JSON in assistant text. **tool-calls** forces provider-native tools and is rejected when unsupported. Most users do not need this flag.

**--effort** *level*
: Provider effort level. Accepted values are **auto**, **low**, **medium**, **high**, **xhigh**, and **max**. Provider/model validation rejects levels that are not supported. For OpenAI Responses, maps to reasoning effort; **gpt-5-pro** accepts only **high**, and **xhigh** is accepted only for known codex-max-or-newer model families. For Anthropic, **low**, **medium**, and **high** send both `output_config.effort` and `thinking.type=adaptive` to the API. **auto** omits both fields. **max** is accepted only where supported and is otherwise rejected.

**--thinking-budget-tokens** *n*
: Anthropic manual thinking budget (legacy/debug flag). Requires **provider=anthropic** and a Claude model that supports extended thinking. Uses `thinking.type=enabled` with `budget_tokens=n`. Cannot be used with non-auto **--effort** or with Opus 4.7+ models. The value must be at least 1024 and less than the effective Anthropic **max_tokens** value.

**--max-output-tokens** *n*
: Provider output-token limit. Supported for Anthropic Messages and OpenAI Responses. For Anthropic it overrides the **max_tokens** request field; the default is 4096 when unset. Anthropic values above 21333 are rejected. OpenAI Chat Completions rejects this flag.

**--max-steps** *n*
: Maximum executed commands before requesting a final summary. 0 uses the default of 100. If an **act** batch exceeds the remaining budget, clnkr executes only the commands that fit and then requests a final summary.

**--full-send**
: Execute every **act** turn immediately. Without this flag, clnkr asks for approval before each command batch in conversational mode. Implied by **-p**.

**-c**, **--continue**
: Resume the most recent session for the current project directory. Saved JSON state messages restore the last persisted working directory. Mutually exclusive with **--trajectory**.

**-l**, **--list-sessions**
: List all saved sessions for the current project directory and exit.

**-S**, **--no-system-prompt**
: Omit the built-in system prompt entirely.

**--system-prompt-append** *text*
: Append *text* to the built-in system prompt after any loaded **AGENTS.md** content.

**--dump-system-prompt**
: Print the composed system prompt and exit. By default this prints the conversational prompt. Use **--dump-system-prompt -p** to print the unattended prompt.

**--load-messages** *file*
: Read a JSON message array from *file* and prepend the messages to the conversation before starting. Host-generated JSON state messages in that transcript restore the current working directory.

**--event-log** *file*
: Write every agent event as a JSONL line to *file*. Each line is a JSON object with **ts**, **type**, and **payload** fields. **ts** is a UTC RFC3339Nano timestamp recorded when clnkr writes the event. Older logs may contain only **type** and **payload**. Opens *file* with `O_APPEND`, so another process can tail the file while clnkr appends.

**--trajectory** *file*
: After the task finishes, write the full message history as a pretty-printed JSON array to *file*. Written before exit, even on error. Only applies to single-task mode (**-p**), not the REPL. Mutually exclusive with **--continue**.

**-v**, **--verbose**
: Show internal decisions (queries, parsing, working directory).

**-V**, **--version**
: Print version and exit.

# INTERACTIVE COMMANDS

At **clnkr>**, press **Up** or **Ctrl-P** to recall an older prompt from this working directory. **Down** or **Ctrl-N** moves forward and restores the draft you started typing. History persists across conversations. Approval and clarification replies entered at dedicated reply prompts stay out of history.

Type or backspace at the end of a single-line draft. **Ctrl-U** clears the draft. **Ctrl-G** opens the whole draft in **$EDITOR**. If **$EDITOR** is unset or empty, clnkr uses **/usr/bin/editor** if it is executable, or **vi** from **$PATH** otherwise. An editor executable can have a path containing spaces. Editor commands with simple space-separated arguments, such as `code --wait`, also work. Use an editor that waits until you close the file. After the editor exits, press **Enter** to submit. If the selected editor fails, clnkr reports the error and restores the original draft.

Terminals with bracketed paste mark the start and end of pasted text. A multiline paste stays in the draft until you press **Enter**. If a paste stalls, pause and press the terminal interrupt key to exit. On older terminals clnkr groups lines that arrive together. Use **Ctrl-G** to review multiline text when the terminal does not mark pastes.

A multiline draft shows its first line and a line count. Press **Ctrl-G** to inspect or edit all lines. clnkr prints the full submission in ordinary terminal scrollback. These keys are available on Linux and macOS when stdin and stderr are terminals and **TERM** is not **dumb**.

**/compact**
: At the idle conversational prompt, summarize older transcript history while keeping the recent working thread intact.

This command is only available at the top-level conversational prompt. Trailing text after **/compact** is rejected. In single-task mode, approval replies, and clarification replies, the literal exact command is rejected with an error rather than triggering compaction.

# ENVIRONMENT

**CLNKR_API_KEY**
: API key for the LLM provider (required).

**CLNKR_PROVIDER**
: Provider adapter semantics.

**CLNKR_PROVIDER_API**
: OpenAI-only API surface override.

**CLNKR_MODEL**
: Default model identifier when **--model** is not provided.

**CLNKR_BASE_URL**
: Default LLM endpoint when **--base-url** is not provided.

# FILES

**AGENTS.md**
: If present in the current directory, its contents are appended to the system prompt as project-specific instructions.

# EXIT STATUS

**0**
: Success.

**1**
: Error (no API key, invalid flags, session load failure, failed final step-limit summary, etc.).

**2**
: In single-task mode or non-interactive **--full-send** mode, the run stopped because the agent asked for clarification. The question is printed to stderr.

# AUTHOR

Brian Cosgrove <cosgroveb@gmail.com>

# SEE ALSO

**clnkr**(3), **clnkr**(7)
