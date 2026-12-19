package clnkr

import (
	"errors"
	"fmt"
	"strings"

	"github.com/clnkr-ai/clnkr/internal/core/protocol"
)

// Turn is a sealed interface for structured model turns.
type Turn = protocol.Turn
type BashAction = protocol.BashAction
type BashBatch = protocol.BashBatch
type ActTurn = protocol.ActTurn
type ClarifyTurn = protocol.ClarifyTurn
type DoneTurn = protocol.DoneTurn
type VerificationStatus = protocol.VerificationStatus
type CompletionVerification = protocol.CompletionVerification
type VerificationCheck = protocol.VerificationCheck

// Usage tracks token consumption for a single LLM call.
type Usage = protocol.Usage

// Response captures one model reply.
// On success Turn is non-nil and ProtocolErr is nil.
// On protocol failure Raw preserves the provider's original assistant text.
type Response = protocol.Response

const VerificationVerified = protocol.VerificationVerified
const VerificationPartiallyVerified = protocol.VerificationPartiallyVerified
const VerificationNotVerified = protocol.VerificationNotVerified

var ErrInvalidJSON = protocol.ErrInvalidJSON
var ErrMissingCommand = protocol.ErrMissingCommand
var ErrEmptyClarify = protocol.ErrEmptyClarify
var ErrEmptySummary = protocol.ErrEmptySummary
var ErrUnknownTurnType = protocol.ErrUnknownTurnType
var ErrContextLengthExceeded = protocol.ErrContextLengthExceeded

// ParseTurn validates an exact canonical turn without recovery or prose extraction.
func ParseTurn(raw string) (Turn, error) { return protocol.ParseTurn(raw) }

// CanonicalTurnJSON marshals a validated turn into the canonical transcript form.
func CanonicalTurnJSON(turn Turn) (string, error) { return protocol.CanonicalTurnJSON(turn) }
func turnName(turn Turn) string {
	return strings.Replace(fmt.Sprintf("%T", turn), "protocol.", "clnkr.", 1)
}

const protocolActExample = `{"type":"act","bash":{"commands":[{"command":"...","workdir":null}]}}`

const protocolDoneExample = `{"type":"done","summary":"...","verification":{"status":"verified","checks":[{"command":"...","outcome":"passed","evidence":"..."}]},"known_risks":[]}`

var protocolErrorTargets = []error{
	ErrInvalidJSON,
	ErrMissingCommand,
	ErrEmptyClarify,
	ErrEmptySummary,
	ErrUnknownTurnType,
}

var protocolErrorReasons = []string{
	"invalid_json",
	"missing_command",
	"empty_clarify",
	"empty_summary",
	"unknown_turn_type",
}

func errorToReason(err error) string {
	for i, target := range protocolErrorTargets {
		if errors.Is(err, target) {
			return protocolErrorReasons[i]
		}
	}
	return "unknown"
}

func protocolCorrectionMessageFor(err error, protocol ActProtocol) string {
	detail := err.Error()
	var hint string
	if normalizeActProtocol(protocol) == ActProtocolToolCalls {
		hint = "Your previous response was ignored and no command ran. For command execution, call the bash tool instead of emitting JSON. For clarification or completion, respond with exactly one JSON object whose type is \"clarify\" or \"done\". If type is \"done\", include summary, \"verification\", and \"known_risks\". verification.status must be one of verified, partially_verified, or not_verified. verification.checks must be an array of concrete checks with command, outcome, and evidence. Do not emit a JSON act turn in tool-call mode. Do not jump to done unless prior command results in this conversation already prove the task is complete."
	} else {
		hint = fmt.Sprintf(
			"Your previous response was ignored and no command ran. Respond with exactly one JSON object for the next turn from the current state. Use this act example as the shape guide: %s. Set type to exactly one of \"act\", \"clarify\", or \"done\". If type is \"act\", include bash. If type is \"clarify\", include question. If type is \"done\", include summary, \"verification\", and \"known_risks\". verification.status must be one of verified, partially_verified, or not_verified. verification.checks must be an array of concrete checks with command, outcome, and evidence. When a field does not apply, omit it or set it to null. Include reasoning in every response; use null if you have nothing to add. Do not emit multiple JSON objects in one response. Do not emit an act turn and a done turn together. If you intended to run commands, resend only that act turn. Do not jump to done unless prior command results in this conversation already prove the task is complete.",
			protocolActExample,
		)
	}
	switch {
	case strings.Contains(detail, "invalid character '|' in string escape code"):
		hint += ` Your command contains \| which is not a valid JSON escape. Use \\| for a literal backslash-pipe, or just | if you do not want a backslash.`
	case strings.Contains(detail, "invalid character '`' in string escape code"):
		hint += " Your command contains \\` which is not a valid JSON escape. Use \\\\` for a literal backslash-backtick, or just ` if you do not want a backslash."
	}
	return fmt.Sprintf("[protocol_error]\nreason: %s\nhint: %s\ndetail: %s\n[/protocol_error]",
		errorToReason(err), hint, detail)
}
