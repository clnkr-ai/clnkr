% clnkr(7) Miscellaneous Information Manual

# NAME

clnkr - coding agent architecture

# DESCRIPTION

**clnkr** is a terminal coding agent with a model-command policy loop: send the
transcript to a model, parse one structured turn, execute approved bash
commands from accepted **act** turns, append command-result messages, and
repeat until **done**, clarification, step limit, cancellation, or policy
error.

The interactive CLI is documented in **clnkr**(1). This page documents
clnkr's act protocol, transcript structure, provider boundary, command
execution model, run metadata, and domain vocabulary.

# ARCHITECTURE

**Agent**
: The runtime object for one run. It owns the transcript, current working
directory, model, executor, environment snapshot, event sink, step limit, and
act protocol.

**Model**
: The provider connection used to send transcript messages to an LLM provider
and return a response.

**Provider adapter**
: The Anthropic, OpenAI Responses, or OpenAI-compatible Chat Completions path
between a provider API and clnkr's canonical protocol.

**Provider structured-output schema**
: The provider-facing schema for APIs that require different JSON wrappers,
tool-call records, or null-field shapes. Provider adapters project those
provider-specific responses into clnkr's canonical **act**, **clarify**, or
**done** turn. The schema includes completion verification fields for **done**
turns.

**CLI config resolver**
: The frontend-owned resolver that applies flag and **CLNKR_** environment
precedence, parses and normalizes base URLs, finds the API key, selects
provider semantics, and returns a **Resolved provider config**.

**Provider request semantics**
: The provider-domain vocabulary and validation for provider, provider API,
request options, model capability checks, and request-option validation.

**Executor**
: The host component that runs one bash action and returns a structured command
result.

**Machine-facing adapter**
: A **clnkrd** process used by an external tool to embed clnkr behavior behind
a stdio JSONL protocol. Its stdout, stderr, and event logs are ordinary
process artifacts that the caller must read and synthesize.

**Transcript**
: The ordered message history sent to the model.

**Transcript formatter**
: The **internal/core/transcript** boundary that formats host-authored
transcript blocks, including state messages, compact blocks, and bounded
command observations. Command-done events keep raw
stdout/stderr; the transcript receives bounded command result JSON.

**Context length backstop**
: Reactive provider context-window failure handling. When a provider reports
that the transcript exceeds the model context window, clnkr compacts older
transcript history through the existing transcript compaction path and retries
the failed model step once. Provider adapters classify the provider failure;
the driver supplies compaction and the run loop owns the failed-step retry
boundary.

**Session persistence**
: The **cmd/internal/clnkrapp** boundary service for frontend saved-session
operations. **cmd/clnkr** lists, saves, and resumes sessions; **cmd/clnkrd**
saves and resumes sessions. **internal/session** owns the local saved-session
file mechanics. A saved-session envelope contains transcript messages and run
metadata.

**Driver**
: The frontend coordinator around **RunWithPolicy**. It starts prompts,
routes compaction requests, chooses approval or full-send policy for a prompt,
turns policy hooks into frontend events, and passes replies back to the run.

**cmd/clnkr**
: The terminal adapter. It resolves CLI inputs, creates the agent and driver,
renders terminal output, reads human replies, and maps terminal outcomes to
exit status.

**cmd/clnkrd**
: The stdio JSONL adapter. It resolves non-interactive inputs, creates the
agent and driver, reads JSONL commands from stdin, writes JSONL events to
stdout, and writes diagnostics to stderr.

Object interactions:

```text
                    +------------------+
                    |     Frontend     |
                    | clnkr / clnkrd   |
                    +---------+--------+
                              |
                              | prompts, approvals,
                              | clarify replies, events
                              v
                    +------------------+
                    |      Driver      |
                    | frontend policy  |
                    +---------+--------+
                              |
                              | run policy hooks
                              v
+------------------+    +-----+------------+    +------------------+
| Provider adapter |<-->|      Agent       |<-->|    Executor      |
| Anthropic/OpenAI |    | run + transcript |    | bash on host     |
+------------------+    +-----+------------+    +------------------+
                              |
                              | owns/appends
                              v
                    +------------------+
                    |   Transcript     |
                    | canonical history|
                    +------------------+
```

The main boundary is **Step** versus **RunWithPolicy**. **Step** prepares the
transcript for one model query, queries the model, records the response or
protocol failure, and returns the parsed turn. **RunWithPolicy** owns the
control loop: appending resource-state messages before queries, retrying after
protocol failures, dispatching turn policy hooks, executing approved act turns,
stopping on done, asking for a final summary at the step limit, and enforcing
step limits. In full-send runs, **RunWithPolicy** also applies an automated
completion gate before accepting **done** turns: it emits a completion-gate
event, appends guidance after rejected or challenged completions, and exits
after repeated invalid completions. **Run** is the full-send entry point; it
delegates to **RunWithPolicy** with a policy that approves act turns and leaves
clarify turns unanswered.

**Agent.Step** remains a single query/parse cycle. The context length backstop,
when configured by the driver, is handled by **RunWithPolicy** after a failed
step so the original user prompt is not appended a second time.

The agent sends **EventModelQueryStart** before each model call and
**EventModelQueryDone** when the call returns, before the agent records the
result. HTTP retries inside the adapter share one pair of events. When the
agent retries a query after compaction, the retry gets its own pair. The
terminal uses these events to time the wait indicator. The event log and
**clnkrd** JSONL stream omit them.

The frontend boundary is **Driver** versus command adapters. **Driver**
coordinates frontend interaction around **RunWithPolicy** by turning approval
and clarify policy hooks into frontend events and accepting replies. It does
not query the Model, parse Turns, or execute commands directly. **cmd/clnkr**
and **cmd/clnkrd** adapt terminal and stdio JSONL surfaces to the driver. The
command adapters use **cmd/internal/clnkrapp** for session persistence;
**internal/session** owns the saved-session file mechanics behind that boundary.

The configuration ownership boundary is **CLI config resolver** versus
**Provider request semantics**. The CLI resolver owns app inputs and user-facing
errors. Provider request semantics define provider/API names and validate
model/request-option combinations before adapters serialize requests. Provider
structured-output schemas and adapters own provider-specific response shapes
and projection into canonical turns.

Process orchestration is outside host policy. Bash is the model's only tool,
and **clnkrd** is an external stdio JSONL adapter, not in-session delegation
machinery. **/delegate** is ordinary user prompt text; the host does not
intercept it or map it to a **clnkrd** process. Tools, editors, wrappers, eval
harnesses, and automation can use the adapter directly. **Driver**,
**ShellExecutor**, provider adapters, provider request semantics, canonical
turns, and **Agent.Step** are unchanged by caller-specific orchestration.

# ACT PROTOCOL

Every accepted model response is a **turn**. There are three turn types:

**act**
: Ask the host to run one or more bash actions.

**clarify**
: Ask the user a non-empty question. If the policy supplies an answer, the
agent appends it and continues. Otherwise the run stops.

**done**
: Summarize completion with structured verification evidence and stop the run
successfully.

Go callers can enable **SuggestedReplies** on the Responses model. The
clarification schema then requires a **choices** array. An empty array
means the question has no suggested replies. The parser ignores unusable
entries, trims whitespace and keeps the first occurrence of each reply.
Missing or malformed suggestions do not invalidate a question. The agent
stores suggestions with the assistant's question for replay. Only the
submitted answer becomes a user message. Other turn types reject **choices**.

An **act** turn contains a **bash batch**. Each **bash action** contains a shell
command and a nullable working directory in canonical JSON. **Max steps** is
the execution cap; if a batch exceeds the remaining command budget, clnkr runs
only the commands that fit and then asks for a final summary.

A **canonical turn** is the internal JSON shape clnkr writes to the transcript
after a provider adapter validates model output into clnkr's turn space:
**act**, **clarify**, or **done**. A **provider turn** is the provider-specific
structured-output shape before that validation. When a compatibility adapter
accepts canonical response text directly, validation still produces the same
canonical turn stored in the transcript.

The CLI **--act-protocol** setting defaults to **auto**. The CLI resolves
**auto** after provider API selection. Anthropic Messages and OpenAI Responses
resolve to **tool-calls** because they support provider-native tool calls using
clnkr's **bash** tool schema. OpenAI Chat Completions and OpenAI-compatible
fallback endpoints resolve to **clnkr-inline**. The resolved runtime protocol
is always concrete: **clnkr-inline** or **tool-calls**.

**clnkr-inline** accepts provider-portable clnkr act JSON in assistant text.
**tool-calls** uses provider-native tool calls with clnkr's **bash** tool
schema for **act** turns, while **clarify** and **done** remain
schema-constrained JSON text. In unattended mode, inline structured output
omits **clarify**; tool-call mode uses tools for actions and a done-only text
schema.

Provider request options such as effort and output-token limits change provider
wire fields. They do not add turn types or change the canonical turn shape.

A **done** turn contains a non-empty summary, a **verification** object, and a
**known_risks** array. Verification status is **verified**,
**partially_verified**, or **not_verified**. **verified** completions include at
least one concrete check with command, outcome, and evidence.
**partially_verified** completions list remaining risks. This makes completion a
claim backed by transcript evidence instead of a summary-only stop signal.

Parser/schema validation happens before any run policy can accept a **done**
turn. In full-send unattended runs, **RunWithPolicy** also applies an automated
completion-quality gate before accepting structurally valid **done** turns. The
gate rejects or challenges incomplete or under-evidenced completions,
challenges one-check or claim/check mismatches once, appends guidance as a
normal user message, and emits a machine-readable completion-gate event.
Approval and interactive policies leave completion quality to the frontend or
user after parser/schema validation.

A **protocol failure** is a model response that cannot be accepted as exactly
one valid turn. When that happens, clnkr appends a **protocol correction** to
the transcript. The correction tells the model why clnkr ignored the previous
response and what shape to emit next.
Final-summary protocol failures record the invalid final response and return an
error instead of appending a protocol correction.

# TRANSCRIPT

The transcript includes human-authored messages and host-authored blocks.
Host-authored blocks use normal transcript roles because they are part of the
conversation sent to the model, but they are not user-authored text.

**User-authored message**
: A transcript message whose content came from the human user.

**Assistant message**
: A transcript message whose content came from the model. Accepted model turns
are stored as canonical assistant JSON. When a normal model query fails
protocol validation, clnkr stores the raw assistant response before appending a
protocol correction.

**Host block**
: A clnkr-authored transcript message.

**Command result block**
: A host block containing a JSON object with **stdout**, **stderr**,
**outcome**, and optional **command**, **feedback**, and **observation**. Exit
outcomes include **exit_code**. Other outcomes include **timeout**,
**cancelled**, **denied**, **skipped**, and **error**. Large command output
streams are compressed before they enter the model transcript. The executor and
command-done events keep raw stdout/stderr, while the transcript receives
bounded **stdout** and **stderr** strings with deterministic markers and
optional **observation** metadata. That metadata is emitted only for compressed
streams and records source, version, compression mode, and original, shown, and
omitted byte counts.

**Bash tool metadata**
: Optional transcript metadata beside message content. It records provider tool
calls, matching bash tool results, and provider/API-scoped replay items. Message
content is canonical clnkr transcript text; adapters use the metadata to replay
tool-call history without duplicating it as plain text.

**State message**
: A host message containing strict JSON current working directory state, for
example **{"type":"state","source":"clnkr","cwd":"/repo"}**.

**Resource state message**
: A host message with **"type":"resource_state"** containing JSON command and
model-turn budget state. It records **commands_used** and
**model_turns_used**. When a command budget is configured, it also records
**commands_remaining** and **max_commands**.

**Compact block**
: A host block containing a summary of older transcript history.

During compaction, clnkr replaces an older transcript prefix with one
**[compact]** tagged JSON block containing **source**, **kind**, and
**summary**. It keeps the recent tail starting at the selected
user-authored message and preserves the latest clnkr cwd state if that state
would otherwise be lost.

Run metadata is not a transcript message. It is emitted as a debug event and
persisted in saved-session envelopes outside the transcript messages so a run
can be inspected without adding configuration values to the model transcript.

# COMMAND EXECUTION

The executor runs commands with **bash -c**. It captures stdout, stderr, exit
code, and, when the shell state trap runs, the post-command working directory
and environment. It can also attach command feedback.

Provider request options affect model calls only. Once a model emits an
accepted **act** turn, command execution sees the same bash batch shape.

The executor always starts each command in its own process group so cancellation
can kill the shell and its children. A **base environment snapshot**, when set,
replaces the parent process environment as the base for the next command. The
executor still adds host control variables such as pager settings and the state
file path.

**Command result**
: The structured outcome of one bash action.

**Command outcome**
: The normalized completion state of a command: exit, timeout, cancelled,
denied, skipped, or error.

**Post-command state**
: The current working directory and environment snapshot captured after a
command runs.

**Base environment snapshot**
: The environment snapshot used instead of the parent process environment as
the base for command execution.

**Command feedback**
: Git-backed host feedback attached to a command result.

**Git baseline**
: The clean-worktree check recorded before a command runs.

Command feedback is emitted only when the command started from a clean git
baseline. The feedback contains changed file paths relative to the final
working directory and, for tracked changes, a combined unstaged plus staged
diff.

On cancellation, clnkr kills the command process group. Child processes should
not survive cancellation while they remain in that process group.

# PROVIDER BOUNDARY

clnkr treats provider APIs as adapters around one internal protocol.

The root Go package exposes **NewResponsesModel** for applications that
supply their own endpoint, credentials and prompt. The constructor and the
CLI share the Responses adapter and provider request validation. The adapter
translates provider JSON into the turn types in **internal/core/protocol**.
Applications use the public names in **clnkr**. See **clnkr**(3).

All three adapters accept response bodies up to 1 MiB (1,048,576 bytes).
They read at most one extra byte to detect an oversized response. A read
failure or excess byte ends the request before the adapter parses the body
or retries an HTTP error. A valid command at the start of an oversized
response cannot run.

Provider resolution is split. **cmd/internal/providerconfig** owns CLI
inputs: flag/env precedence, **CLNKR_** names, API key lookup, base URL parsing,
and user-facing configuration errors. **internal/providers/providerconfig** owns
provider-domain semantics: provider/API constants, provider request options,
model capability predicates, and request-option validation.

For OpenAI, clnkr can use the Responses API or an OpenAI-compatible Chat
Completions API. **provider-api=auto** selects Responses for known supported
OpenAI model names and model names matching OpenAI model-name patterns, and
keeps known non-OpenAI model-name patterns on Chat Completions.
OpenAI-compatible Chat Completions endpoints are requested with JSON-schema
structured output. For compatibility with servers that accept the schema
request but do not enforce clnkr's provider wrapper, the Chat Completions
adapter also accepts response text that is exactly one canonical
**clnkr-inline** turn.

For Anthropic, clnkr uses the Messages API and asks for structured JSON output
through the provider adapter.

**tool-calls** requires a provider API that can accept tools, return
tool calls with IDs, accept tool results, and let the adapter map calls/results
without prompt parsing. Anthropic Messages uses a custom **bash** tool. OpenAI
Responses uses a strict function tool named **bash**. OpenAI Chat Completions
is rejected for tool-call mode.

Provider adapters serialize validated provider request options. They do not
resolve **CLNKR_** environment variables, choose API keys, or parse CLI base
URLs. They still join provider endpoint paths against the configured base URL so
direct adapter construction and CLI config resolution follow the same request
path rules.

**Response**
: One provider reply plus usage, optional protocol failure, native bash tool
calls, and provider replay data.

**Raw response**
: Provider output retained with the response, especially for protocol failures
and tool-call replay debugging. Depending on the provider path, this may be
assistant text or a raw provider payload, and may be present on successful
tool-call responses.

**Usage**
: Token accounting for one model call.

**Refusal**
: A provider-declared refusal instead of usable model text.

**Structured output**
: JSON text requested through provider structured-output support. It normally
contains exactly one provider turn. The OpenAI-compatible Chat Completions
adapter may also accept exactly one canonical **clnkr-inline** turn as response
text. In tool-call mode, bash acts use native provider tool calls.

# RUN METADATA

**Run metadata** records the clnkr version, provider selection, model, system
prompt hash, act protocol, and provider request options. It is emitted once as
an **EventDebug** message containing JSON metadata and persisted with saved
sessions.

**Requested metadata**
: The provider request options after parsing, preserving whether the user
explicitly requested **--effort auto**.

**Effective metadata**
: The provider request options clnkr will put on provider calls after
validation and defaults.

Run metadata includes the selected **act_protocol**. Requested and effective
metadata use the same top-level JSON fields: **effort**, **output**, and
**anthropic_manual**. For effort, omitted and explicit **auto** are distinct in
requested metadata. Effective metadata omits the effort level for **auto**
because clnkr sends no provider effort field for it. For Anthropic, effective
metadata also records the Anthropic thinking mode and effective
**anthropic_max_tokens**.

# GLOSSARY

**Act proposal**
: The approval-mode prompt text shown before an accepted act turn executes.

**Act turn**
: A turn that asks the host to run one or more bash actions.

**Approval mode**
: A **RunWithPolicy** policy that asks before executing parsed act turns.

**Bash action**
: One shell command plus a working directory, represented as nullable
**workdir** in canonical JSON and omitted when empty in Go.

**Bash batch**
: The ordered list of bash actions in a single act turn.

**Bash tool call**
: A provider-native tool call using clnkr's **bash** tool schema, projected
into one bash action.

**Bash tool call ID**
: The opaque provider ID attached to a bash tool call and its matching
tool result.

**Bash tool result**
: The provider-native result paired with a bash tool call ID after execution,
denial, or skipping.

**Base environment snapshot**
: The environment snapshot used instead of the parent process environment as
the base for command execution.

**Canonical turn**
: The internal JSON shape used by core code and persisted assistant transcript
messages.

**CLI config resolver**
: The frontend-owned resolver that turns CLI inputs and **CLNKR_** environment
variables into a **Resolved provider config**.

**Command outcome**
: The normalized command result outcome type: exit, timeout, cancelled, denied,
skipped, or error.

**Completion gate**
: The full-send policy check that rejects or challenges structurally valid
**done** turns before accepting completion.

**Clarify turn**
: A turn that asks the user a non-empty question. Policies may answer and
continue, or stop when no answer is available.

**Done turn**
: A turn that summarizes completion and stops the run successfully.

**Driver**
: The frontend coordinator that turns policy hooks and top-level frontend
requests into terminal or JSONL interaction.

**Executor**
: The interface for running one shell command and returning a structured
command result.

**Effective metadata**
: The provider request state after validation, defaults, and provider-specific
mapping.

**Effort level**
: A provider-neutral effort request: **auto**, **low**, **medium**, **high**,
**xhigh**, or **max**.

**Manual thinking budget**
: The Anthropic-only legacy request for **thinking.type=enabled** with an
explicit token budget.

**Max output tokens**
: A provider request for the maximum response output token count.

**Final summary query**
: The done-only model query clnkr sends after the step limit is reached.

**Provider API**
: The OpenAI API surface selected for an OpenAI run: **auto**,
**openai-responses**, or **openai-chat-completions**.

**Provider request options**
: The provider-neutral request settings clnkr validates before constructing a
provider adapter request.

**Act protocol**
: How the model proposes command execution. User config accepts **auto**,
**clnkr-inline**, or **tool-calls**. Runtime surfaces receive only concrete
**clnkr-inline** or **tool-calls**.

**Provider base URL**
: The configured provider API root that provider adapters join with their API
endpoint paths.

**Provider request semantics**
: Provider-domain rules for provider/API names, model capability checks, and
request-option validation.

**Provider turn**
: The provider-specific structured-output wrapper that a provider adapter
projects into a canonical turn.

**Provider replay item**
: Provider/API-scoped data that must be sent back with later tool-call
history, such as an OpenAI Responses reasoning item.

**Recent tail**
: The un-compacted suffix of the transcript preserved during compaction.

**Resolved provider config**
: The app-facing result of config resolution: provider, provider API, model,
base URL, API key, act protocol, and validated provider request options.

**Requested metadata**
: The normalized provider request state derived from CLI inputs before provider
defaults and mapping.

**Resource state message**
: A host-authored transcript message with **"type":"resource_state"**
containing **commands_used**, **model_turns_used**, and optional command budget
fields.

**Run metadata**
: The version, provider selection, act protocol, system prompt hash, and
requested and effective request metadata for one run.

**RunWithPolicy**
: The run loop with policy hooks for approval and clarification interaction.

**Step**
: One model query plus protocol parsing cycle.

**Step limit**
: The maximum number of commands an agent run may execute before asking for a
final summary.

**Remaining step budget**
: The number of commands left before the step limit is reached.

**Turn**
: One structured model response in the agent protocol.

# SEE ALSO

**clnkr**(1), **clnkrd**(1), **clnkr**(3)
