% clnkr(3) Library Functions Manual

# NAME

clnkr - Go package for embedding the clnkr agent loop

# SYNOPSIS

```go
import "github.com/clnkr-ai/clnkr"

agent := clnkr.NewAgent(model, executor, cwd)
err := agent.Run(ctx, "inspect the repository")
```

# DESCRIPTION

Package **clnkr** exposes the agent loop used by **clnkr**(1). It is the
public Go import surface for callers that want to embed clnkr in another
frontend, test harness, or orchestration process.

Use **NewResponsesModel** for the OpenAI Responses API or supply your own
**Model**. Choose an **Executor** to run commands and return structured
results. **Agent.Run** approves commands without asking the user.

Use **Agent.Run** for unattended execution. Use **Agent.RunWithPolicy** when a
frontend needs approval or clarification hooks while preserving the run loop's
protocol retry, step-limit, command execution, and final-summary behavior. Use
**Agent.Step** with **Agent.ExecuteTurn** or **Agent.RejectTurn** for custom
turn loops.

# API

**NewAgent**(*model*, *executor*, *cwd*)
: Constructs an **Agent** with **DefaultMaxSteps**.

**Model**
: Interface for model adapters. **Query** receives transcript messages and
returns a **Response**.

**NewResponsesModel**(*opts*)
: Returns a **Model** and an error. The constructor validates the configuration
without contacting the server. The model uses native Bash tool calls.
Set **Agent.ActProtocol** to **ActProtocolToolCalls** so the agent gives the
model matching instructions after a protocol error.

**ResponsesOptions**
: Supply an absolute HTTP or HTTPS **BaseURL**, a **Model** name, the
**APIKey** and a **SystemPrompt**. The adapter appends **/responses** to
the base path. The caller chooses the destination and supplies credentials.
The constructor reads no CLI flags or environment settings.

**ResponsesOptions.ReasoningEffort**
: Uses the same model and effort checks as the CLI. Leave this field empty
or set it to **auto** to omit the effort from requests.

**ResponsesOptions.SuggestedReplies**
: Set this field to true to request suggested replies with a clarification
question. Read **ClarifyTurn.Choices** from **EventResponse.Turn**.
The question remains valid when the model supplies no usable suggestions.
**RunPolicy.Clarify** receives the question alone.

**FinalSummaryModel**
: The Responses model also implements **QueryFinal**. At the step limit
the agent uses this method to request a **done** turn without tools.

**Agent.Notify**
: Set this callback to receive typed events. **EventModelQueryStart** and
**EventModelQueryDone** bracket each agent call to **Query** or **QueryFinal**.
The second event means the call returned, even on error or cancellation.
**EventResponse** carries a valid model turn. The policy can still reject
a command or a completion.

**Executor**
: Interface for command runners. **Execute** receives a command and working
directory and returns a **CommandResult** with one required typed outcome.

**ShellExecutor**
: Built-in Unix bash executor.

**Agent.Run**
: Runs the full-send policy loop until **done**, clarification, error, or step
limit. A **clarify** turn returns **ErrClarificationNeeded**.

**Agent.RunWithPolicy**
: Runs the same loop as **Agent.Run** with caller-supplied **RunPolicy** hooks.

**RunPolicy**
: Interface for **DecideAct** and **Clarify** hooks.

**ActProposal**, **ActDecision**, **ActDecisionApprove**, **ActDecisionReject**
: Approval proposal and decision types used by **RunWithPolicy**.

**FullSendPolicy**
: Policy implementation used by **Agent.Run**.

**Agent.Step**
: Queries the model once and returns a **Response**. It does not execute
commands. Successful turns are in **Response.Turn**; protocol failures are in
**Response.ProtocolErr**.

**Agent.ExecuteTurn**
: Runs an accepted **ActTurn** and appends command result blocks to the
transcript. It returns an **ExecutionResult** containing the number of commands
actually attempted.

**Agent.ExecuteTurnWithSkipped**
: Runs an accepted **ActTurn** and records skipped bash tool calls.

**Agent.AppendUserMessage**
: Appends caller-authored input to the transcript.

**Agent.RejectTurn**
: Records that an approval-mode **ActTurn** was not executed.

**Agent.RequestStepLimitSummary**
: Asks the model for a final **done** turn after the caller exhausts its step
budget.

**Agent.Messages**
: Returns a cloned transcript.

**Agent.Compact**
: Rewrites older transcript history through a caller-supplied **Compactor**.

**ParseTurn**
: Validates canonical clnkr turn JSON.

**CanonicalTurnJSON**
: Marshals a validated turn into canonical transcript JSON.

**ActProtocol**, **ParseActProtocol**
: Select and validate the model act protocol.

**BashToolCall**, **BashToolResult**, **ProviderReplayItem**
: Provider-neutral transcript fields for native bash tool call replay.

**LoadPromptWithOptions**
: Builds the system prompt with optional **AGENTS.md** layers.

Run **go doc github.com/clnkr-ai/clnkr** for the complete exported API.

# EXAMPLE

This example connects an agent to a Responses server. The caller supplies
the executor and a function that displays the question and suggested replies.
If **Run** returns **ErrClarificationNeeded**, call **Run** again on the same
agent with the user's answer.

```go
package assistant

import "github.com/clnkr-ai/clnkr"

func NewAgent(base, key, name, prompt string, exec clnkr.Executor,
	show func(string, []string)) (*clnkr.Agent, error) {
	model, err := clnkr.NewResponsesModel(clnkr.ResponsesOptions{
		BaseURL:          base,
		APIKey:           key,
		Model:            name,
		SystemPrompt:     prompt,
		SuggestedReplies: true,
	})
	if err != nil {
		return nil, err
	}
	agent := clnkr.NewAgent(model, exec, ".")
	agent.ActProtocol = clnkr.ActProtocolToolCalls
	agent.Notify = func(event clnkr.Event) {
		if response, ok := event.(clnkr.EventResponse); ok {
			if turn, ok := response.Turn.(*clnkr.ClarifyTurn); ok {
				show(turn.Question, turn.Choices)
			}
		}
	}
	return agent, nil
}
```

# NOTES

The root package is the public library surface. Packages below **internal/**
are not importable by external callers.

The built-in **ShellExecutor** assumes Unix process semantics and bash.
Windows is unsupported.

# COPYRIGHT

Copyright 2026 Brian Cosgrove. Licensed under the Apache License, Version
2.0.

# SEE ALSO

**clnkr**(1), **clnkr**(7), **go**(1)
