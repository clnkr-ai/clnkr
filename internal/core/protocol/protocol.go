package protocol

import (
	"errors"

	"github.com/clnkr-ai/clnkr/internal/core/transcript"
)

// Turn is a sealed interface for structured model turns.
type Turn interface{ turn() }

type BashAction struct {
	ID      string `json:"-"`
	Command string `json:"command"`
	Workdir string `json:"workdir,omitempty"`
}

type BashBatch struct {
	Commands []BashAction `json:"commands"`
}

type ActTurn struct {
	Bash      BashBatch `json:"bash"`
	Reasoning string    `json:"reasoning,omitempty"`
}

type ClarifyTurn struct {
	Choices   []string `json:"choices,omitempty"`
	Question  string   `json:"question"`
	Reasoning string   `json:"reasoning,omitempty"`
}

type DoneTurn struct {
	Summary      string                 `json:"summary"`
	Verification CompletionVerification `json:"verification"`
	KnownRisks   []string               `json:"known_risks"`
	Reasoning    string                 `json:"reasoning,omitempty"`
}

type VerificationStatus string

const (
	VerificationVerified          VerificationStatus = "verified"
	VerificationPartiallyVerified VerificationStatus = "partially_verified"
	VerificationNotVerified       VerificationStatus = "not_verified"
)

type CompletionVerification struct {
	Status VerificationStatus  `json:"status"`
	Checks []VerificationCheck `json:"checks"`
}

type VerificationCheck struct {
	Command  string `json:"command"`
	Outcome  string `json:"outcome"`
	Evidence string `json:"evidence"`
}

func (ActTurn) turn()     {}
func (ClarifyTurn) turn() {}
func (DoneTurn) turn()    {}

func TurnPointer(turn Turn) Turn {
	switch v := turn.(type) {
	case ActTurn:
		return &v
	case ClarifyTurn:
		return &v
	case DoneTurn:
		return &v
	default:
		return turn
	}
}

type jsonEnvelope struct {
	Choices      []string                `json:"choices,omitempty"`
	Type         string                  `json:"type"`
	Bash         *jsonBashEnvelope       `json:"bash,omitempty"`
	Question     string                  `json:"question,omitempty"`
	Summary      string                  `json:"summary,omitempty"`
	Verification *CompletionVerification `json:"verification,omitempty"`
	KnownRisks   any                     `json:"known_risks,omitempty"`
	Reasoning    string                  `json:"reasoning,omitempty"`
}

type jsonBashEnvelope struct {
	Commands []jsonCommand `json:"commands"`
}

type jsonCommand struct {
	Command string  `json:"command"`
	Workdir *string `json:"workdir"`
}

var (
	ErrInvalidJSON           = errors.New("invalid JSON")
	ErrMissingCommand        = errors.New("act turn requires at least one command")
	ErrEmptyClarify          = errors.New("clarify turn requires non-empty question")
	ErrEmptySummary          = errors.New("done turn requires non-empty summary")
	ErrUnknownTurnType       = errors.New("unknown turn type")
	ErrContextLengthExceeded = errors.New("context length exceeded")
)

// Usage tracks token consumption for a single LLM call.
type Usage struct {
	InputTokens  int
	OutputTokens int
}

// Response captures one model reply.
// On success Turn is non-nil and ProtocolErr is nil.
// On protocol failure Raw preserves the provider's original assistant text.
type Response struct {
	Turn           Turn
	Raw            string
	Usage          Usage
	ProtocolErr    error
	BashToolCalls  []transcript.BashToolCall
	ProviderReplay []transcript.ProviderReplayItem
}
