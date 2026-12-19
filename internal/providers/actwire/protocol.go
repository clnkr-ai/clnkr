package actwire

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/clnkr-ai/clnkr/internal/core/protocol"
	"github.com/clnkr-ai/clnkr/internal/core/transcript"
)

type wireEnvelope struct {
	Turn wireTurn `json:"turn"`
}

type wireTurn struct {
	Choices      []string                         `json:"choices,omitempty"`
	Type         string                           `json:"type"`
	Bash         *wireBash                        `json:"bash"`
	Question     any                              `json:"question"`
	Summary      any                              `json:"summary"`
	Verification *protocol.CompletionVerification `json:"verification,omitempty"`
	KnownRisks   any                              `json:"known_risks,omitempty"`
	Reasoning    any                              `json:"reasoning"`
}

type wireBash struct {
	Commands []wireCommand `json:"commands"`
}

type wireCommand struct {
	Command string  `json:"command"`
	Workdir *string `json:"workdir"`
}

func RequestSchema() map[string]any {
	return turnSchema(actTurnSchema(), clarifyTurnSchema(false), doneTurnSchema())
}

func UnattendedRequestSchema() map[string]any { return turnSchema(actTurnSchema(), doneTurnSchema()) }
func FinalTurnSchema(suggest bool) map[string]any {
	return turnSchema(clarifyTurnSchema(suggest), doneTurnSchema())
}
func DoneOnlySchema() map[string]any { return turnSchema(doneTurnSchema()) }

func turnSchema(choices ...any) map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"turn": map[string]any{
				"anyOf": choices,
			},
		},
		"required": []string{"turn"},
	}
}

func actTurnSchema() map[string]any {
	commands := map[string]any{
		"type":     "array",
		"minItems": 1,
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"command": map[string]any{"type": "string"},
				"workdir": nullableStringSchema(),
			},
			"required": []string{"command", "workdir"},
		},
	}

	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"type": map[string]any{
				"type":  "string",
				"const": "act",
			},
			"bash": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"commands": commands,
				},
				"required": []string{"commands"},
			},
			"question":  map[string]any{"type": "null"},
			"summary":   map[string]any{"type": "null"},
			"reasoning": nullableStringSchema(),
		},
		"required": []string{"type", "bash", "question", "summary", "reasoning"},
	}
}

func clarifyTurnSchema(suggest bool) map[string]any {
	properties := map[string]any{
		"type":      map[string]any{"type": "string", "const": "clarify"},
		"bash":      map[string]any{"type": "null"},
		"question":  map[string]any{"type": "string"},
		"summary":   map[string]any{"type": "null"},
		"reasoning": nullableStringSchema(),
	}
	required := []string{"type", "bash", "question", "summary", "reasoning"}
	if suggest {
		properties["choices"] = map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string"},
		}
		required = append(required, "choices")
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
		"required":             required,
	}
}

func doneTurnSchema() map[string]any {
	checkSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"command":  map[string]any{"type": "string"},
			"outcome":  map[string]any{"type": "string"},
			"evidence": map[string]any{"type": "string"},
		},
		"required": []string{"command", "outcome", "evidence"},
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"type": map[string]any{
				"type":  "string",
				"const": "done",
			},
			"bash":     map[string]any{"type": "null"},
			"question": map[string]any{"type": "null"},
			"summary":  map[string]any{"type": "string"},
			"verification": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"status": map[string]any{
						"type": "string",
						"enum": []string{"verified", "partially_verified", "not_verified"},
					},
					"checks": map[string]any{
						"type":  "array",
						"items": checkSchema,
					},
				},
				"required": []string{"status", "checks"},
			},
			"known_risks": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string"},
			},
			"reasoning": nullableStringSchema(),
		},
		"required": []string{
			"type",
			"bash",
			"question",
			"summary",
			"verification",
			"known_risks",
			"reasoning",
		},
	}
}

func nullableStringSchema() map[string]any {
	return map[string]any{
		"anyOf": []any{
			map[string]any{"type": "string"},
			map[string]any{"type": "null"},
		},
	}
}

func NormalizeMessagesForProvider(messages []transcript.Message) []transcript.Message {
	normalized := make([]transcript.Message, len(messages))
	for i, msg := range messages {
		normalized[i] = msg
		if msg.Role != "assistant" {
			continue
		}
		if turn, err := ParseProviderTurn(msg.Content); err == nil {
			if wrapped, err := providerJSON(turn); err == nil {
				normalized[i].Content = wrapped
			}
			continue
		}
		if turn, err := protocol.ParseTurn(msg.Content); err == nil {
			if wrapped, err := providerJSON(turn); err == nil {
				normalized[i].Content = wrapped
			}
		}
	}
	return normalized
}

func ParseProviderTurn(raw string) (protocol.Turn, error) {
	innerRaw, err := extractWrappedTurn(raw)
	if err != nil {
		return nil, err
	}
	if err := validateWrappedTurnShape(innerRaw); err != nil {
		return nil, err
	}

	var payload wireTurnPayload
	dec := json.NewDecoder(strings.NewReader(innerRaw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidJSON, err)
	}
	if err := ensureSingleJSONObject(dec); err != nil {
		return nil, fmt.Errorf("%w: %v", protocol.ErrInvalidJSON, err)
	}
	payload.Question = normalizeHumanText(payload.Question)
	payload.Summary = normalizeHumanText(payload.Summary)
	payload.Reasoning = normalizeHumanText(payload.Reasoning)
	return turnFromProviderPayload(payload)
}

type wireTurnPayload struct {
	Choices      json.RawMessage                  `json:"choices"`
	Type         string                           `json:"type"`
	Bash         *wireBash                        `json:"bash"`
	Question     string                           `json:"question"`
	Summary      string                           `json:"summary"`
	Verification *protocol.CompletionVerification `json:"verification"`
	KnownRisks   []string                         `json:"known_risks"`
	Reasoning    string                           `json:"reasoning"`
}

func extractWrappedTurn(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty response", protocol.ErrInvalidJSON)
	}

	var envFields map[string]json.RawMessage
	dec := json.NewDecoder(strings.NewReader(trimmed))
	if err := dec.Decode(&envFields); err != nil {
		return "", fmt.Errorf("%w: %v", protocol.ErrInvalidJSON, err)
	}
	if err := ensureSingleJSONObject(dec); err != nil {
		return "", fmt.Errorf("%w: %v", protocol.ErrInvalidJSON, err)
	}

	turnRaw, ok := envFields["turn"]
	if !ok {
		return "", fmt.Errorf(
			"%w: missing required structured output field %q",
			protocol.ErrInvalidJSON,
			"turn",
		)
	}
	if len(envFields) != 1 {
		for field := range envFields {
			if field != "turn" {
				return "", fmt.Errorf(
					"%w: unknown structured output field %q",
					protocol.ErrInvalidJSON,
					field,
				)
			}
		}
	}

	var turnFields map[string]json.RawMessage
	if err := json.Unmarshal(turnRaw, &turnFields); err != nil {
		return "", fmt.Errorf(
			"%w: structured output field %q must be object",
			protocol.ErrInvalidJSON,
			"turn",
		)
	}
	if turnFields == nil {
		return "", fmt.Errorf(
			"%w: structured output field %q must be object",
			protocol.ErrInvalidJSON,
			"turn",
		)
	}
	return string(turnRaw), nil
}

func validateWrappedTurnShape(raw string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return fmt.Errorf("%w: %v", protocol.ErrInvalidJSON, err)
	}
	turnType, err := stringField(fields, "type", "type")
	if err != nil {
		return err
	}

	switch turnType {
	case "act":
		return validateActShape(fields)
	case "clarify":
		if err := rejectNonNullField(
			fields,
			"bash",
			"clarify turn only allows bash when it is null or omitted",
		); err != nil {
			return err
		}
		if err := rejectNonNullField(
			fields,
			"summary",
			"clarify turn only allows summary when it is null or omitted",
		); err != nil {
			return err
		}
	case "done":
		return validateDoneShape(fields)
	}
	return nil
}

func validateActShape(fields map[string]json.RawMessage) error {
	bashFields, err := objectField(fields, "bash", "bash")
	if err != nil {
		return err
	}
	commands, err := rawArrayField(bashFields, "commands", "bash.commands")
	if err != nil {
		return err
	}
	if len(commands) == 0 {
		return fmt.Errorf(
			"%w: structured output field %q must contain at least 1 item",
			protocol.ErrInvalidJSON,
			"bash.commands",
		)
	}
	for i, rawCommand := range commands {
		if err := validateCommandShape(rawCommand, i); err != nil {
			return err
		}
	}
	if err := rejectNonNullField(
		fields,
		"question",
		"act turn only allows question when it is null or omitted",
	); err != nil {
		return err
	}
	return rejectNonNullField(
		fields,
		"summary",
		"act turn only allows summary when it is null or omitted",
	)
}

func validateCommandShape(raw json.RawMessage, index int) error {
	field := fmt.Sprintf("bash.commands[%d]", index)
	commandFields, err := objectValue(raw, field)
	if err != nil {
		return err
	}
	for _, name := range []string{"command", "workdir"} {
		if _, err := requiredField(
			commandFields,
			name,
			fmt.Sprintf("%s.%s", field, name),
		); err != nil {
			return err
		}
	}
	if _, err := stringField(commandFields, "command", field+".command"); err != nil {
		return err
	}
	return nullableStringField(commandFields, "workdir", field+".workdir")
}

func validateDoneShape(fields map[string]json.RawMessage) error {
	if err := rejectNonNullField(
		fields,
		"bash",
		"done turn only allows bash when it is null or omitted",
	); err != nil {
		return err
	}
	if err := rejectNonNullField(
		fields,
		"question",
		"done turn only allows question when it is null or omitted",
	); err != nil {
		return err
	}
	for _, field := range []string{"summary", "verification", "known_risks"} {
		if _, err := requiredField(fields, field, field); err != nil {
			return err
		}
	}
	if err := stringArrayField(fields, "known_risks", "known_risks"); err != nil {
		return err
	}
	verificationFields, err := objectField(fields, "verification", "verification")
	if err != nil {
		return err
	}
	rawChecks, err := requiredField(verificationFields, "checks", "verification.checks")
	if err != nil {
		return err
	}
	if string(rawChecks) == "null" {
		return fmt.Errorf(
			"%w: structured output field %q must be array",
			protocol.ErrInvalidJSON,
			"verification.checks",
		)
	}
	return nil
}

func requiredField(fields map[string]json.RawMessage, key, label string) (json.RawMessage, error) {
	raw, ok := fields[key]
	if !ok {
		return nil, fmt.Errorf(
			"%w: missing required structured output field %q",
			protocol.ErrInvalidJSON,
			label,
		)
	}
	return raw, nil
}

func stringField(fields map[string]json.RawMessage, key, label string) (string, error) {
	raw, err := requiredField(fields, key, label)
	if err != nil {
		return "", err
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf(
			"%w: structured output field %q must be string",
			protocol.ErrInvalidJSON,
			label,
		)
	}
	return value, nil
}

func nullableStringField(fields map[string]json.RawMessage, key, label string) error {
	raw, err := requiredField(fields, key, label)
	if err != nil {
		return err
	}
	if string(raw) == "null" {
		return nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf(
			"%w: structured output field %q must be string or null",
			protocol.ErrInvalidJSON,
			label,
		)
	}
	return nil
}

func objectField(
	fields map[string]json.RawMessage,
	key, label string,
) (map[string]json.RawMessage, error) {
	raw, err := requiredField(fields, key, label)
	if err != nil {
		return nil, err
	}
	return objectValue(raw, label)
}

func objectValue(raw json.RawMessage, field string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf(
			"%w: structured output field %q must be object",
			protocol.ErrInvalidJSON,
			field,
		)
	}
	if fields == nil {
		return nil, fmt.Errorf(
			"%w: structured output field %q must be object",
			protocol.ErrInvalidJSON,
			field,
		)
	}
	return fields, nil
}

func rawArrayField(
	fields map[string]json.RawMessage,
	key, label string,
) ([]json.RawMessage, error) {
	raw, err := requiredField(fields, key, label)
	if err != nil {
		return nil, err
	}
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf(
			"%w: structured output field %q must be array",
			protocol.ErrInvalidJSON,
			label,
		)
	}
	return values, nil
}

func stringArrayField(fields map[string]json.RawMessage, key, label string) error {
	raw, err := requiredField(fields, key, label)
	if err != nil {
		return err
	}
	if string(raw) == "null" {
		return fmt.Errorf(
			"%w: structured output field %q must be array of strings",
			protocol.ErrInvalidJSON,
			label,
		)
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf(
			"%w: structured output field %q must be array of strings",
			protocol.ErrInvalidJSON,
			label,
		)
	}
	return nil
}

func rejectNonNullField(fields map[string]json.RawMessage, field, detail string) error {
	raw, ok := fields[field]
	if ok && string(raw) != "null" {
		return fmt.Errorf("%w: %s", protocol.ErrInvalidJSON, detail)
	}
	return nil
}

func turnFromProviderPayload(payload wireTurnPayload) (protocol.Turn, error) {
	if payload.Type != "clarify" && payload.Choices != nil {
		return nil, fmt.Errorf("%w: choices requires a clarify turn", protocol.ErrInvalidJSON)
	}
	switch payload.Type {
	case "act":
		if payload.Bash == nil || len(payload.Bash.Commands) == 0 {
			return nil, protocol.ErrMissingCommand
		}
		actions := make([]protocol.BashAction, 0, len(payload.Bash.Commands))
		for _, command := range payload.Bash.Commands {
			if strings.TrimSpace(command.Command) == "" {
				return nil, protocol.ErrMissingCommand
			}
			action := protocol.BashAction{Command: command.Command}
			if command.Workdir != nil {
				action.Workdir = *command.Workdir
			}
			actions = append(actions, action)
		}
		return &protocol.ActTurn{
			Bash:      protocol.BashBatch{Commands: actions},
			Reasoning: payload.Reasoning,
		}, nil
	case "clarify":
		if strings.TrimSpace(payload.Question) == "" {
			return nil, protocol.ErrEmptyClarify
		}
		return &protocol.ClarifyTurn{
			Question:  payload.Question,
			Choices:   protocol.ParseChoices(payload.Choices, normalizeHumanText),
			Reasoning: payload.Reasoning,
		}, nil
	case "done":
		if payload.Summary == "" {
			return nil, protocol.ErrEmptySummary
		}
		verification, err := providerCompletionVerification(
			payload.Verification,
			payload.KnownRisks,
		)
		if err != nil {
			return nil, err
		}
		return &protocol.DoneTurn{
			Summary:      payload.Summary,
			Verification: verification,
			KnownRisks:   cloneStrings(payload.KnownRisks),
			Reasoning:    payload.Reasoning,
		}, nil
	case "":
		return nil, fmt.Errorf("%w: missing type field", protocol.ErrUnknownTurnType)
	default:
		return nil, fmt.Errorf("%w: %q", protocol.ErrUnknownTurnType, payload.Type)
	}
}

func providerCompletionVerification(
	raw *protocol.CompletionVerification,
	knownRisks []string,
) (protocol.CompletionVerification, error) {
	if raw == nil {
		return protocol.CompletionVerification{}, fmt.Errorf(
			"%w: missing required field %q",
			protocol.ErrInvalidJSON,
			"verification",
		)
	}
	raw.Status = protocol.VerificationStatus(strings.TrimSpace(string(raw.Status)))
	if err := protocol.ValidateDoneVerification(*raw, knownRisks); err != nil {
		return protocol.CompletionVerification{}, err
	}
	return *raw, nil
}

func providerJSON(turn protocol.Turn) (string, error) {
	env, err := wrappedEnvelope(turn)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("provider turn json: %w", err)
	}
	return string(body), nil
}

func wrappedEnvelope(turn protocol.Turn) (wireEnvelope, error) {
	var out wireTurn
	switch v := protocol.TurnPointer(turn).(type) {
	case *protocol.ActTurn:
		if v == nil {
			return wireEnvelope{}, fmt.Errorf(
				"provider turn json: %w: nil *ActTurn",
				errUnsupportedTurn,
			)
		}
		out = wireTurn{
			Type:      "act",
			Bash:      &wireBash{Commands: wireCommands(v.Bash.Commands)},
			Reasoning: nullableString(v.Reasoning),
		}
	case *protocol.ClarifyTurn:
		if v == nil {
			return wireEnvelope{}, fmt.Errorf(
				"provider turn json: %w: nil *ClarifyTurn",
				errUnsupportedTurn,
			)
		}
		out = wireTurn{
			Type:      "clarify",
			Question:  v.Question,
			Choices:   v.Choices,
			Reasoning: nullableString(v.Reasoning),
		}
	case *protocol.DoneTurn:
		if v == nil {
			return wireEnvelope{}, fmt.Errorf(
				"provider turn json: %w: nil *DoneTurn",
				errUnsupportedTurn,
			)
		}
		verification := v.Verification
		verification.Checks = append([]protocol.VerificationCheck{}, verification.Checks...)
		out = wireTurn{
			Type:         "done",
			Summary:      v.Summary,
			Verification: &verification,
			KnownRisks:   cloneStrings(v.KnownRisks),
			Reasoning:    nullableString(v.Reasoning),
		}
	case nil:
		return wireEnvelope{}, fmt.Errorf("provider turn json: %w: nil turn", errUnsupportedTurn)
	default:
		return wireEnvelope{}, fmt.Errorf("provider turn json: %w: %T", errUnsupportedTurn, turn)
	}
	return wireEnvelope{Turn: out}, nil
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}

func wireCommands(commands []protocol.BashAction) []wireCommand {
	wire := make([]wireCommand, 0, len(commands))
	for _, command := range commands {
		wire = append(wire, wireCommand{
			Command: command.Command,
			Workdir: workdirPtr(command.Workdir),
		})
	}
	return wire
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

var errUnsupportedTurn = errors.New("unsupported turn")

func ensureSingleJSONObject(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

var escapedListMarker = regexp.MustCompile(`(?m)^\\([*-])\s`)
var inlineEscapedListMarker = regexp.MustCompile(`\\([*-])\s`)

func normalizeHumanText(value string) string {
	if value == "" || !strings.Contains(value, `\`) {
		return value
	}

	normalized := value
	for range 2 {
		decoded, ok := decodeEscapedHumanText(normalized)
		if !ok || decoded == normalized {
			break
		}
		normalized = decoded
	}

	normalized = escapedListMarker.ReplaceAllString(normalized, `$1 `)
	if strings.Contains(normalized, "\n- ") ||
		strings.Contains(normalized, "\n* ") ||
		strings.HasPrefix(normalized, "- ") ||
		strings.HasPrefix(normalized, "* ") {
		normalized = inlineEscapedListMarker.ReplaceAllString(normalized, "\n$1 ")
	}
	return normalized
}

func decodeEscapedHumanText(value string) (string, bool) {
	if !strings.Contains(value, `\n`) &&
		!strings.Contains(value, `\r`) &&
		!strings.Contains(value, `\\-`) &&
		!strings.Contains(value, `\\*`) &&
		!strings.Contains(value, `\"`) {
		return "", false
	}

	quoted := `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
	decoded, err := strconv.Unquote(quoted)
	if err != nil {
		return "", false
	}
	return decoded, true
}

func workdirPtr(workdir string) *string {
	if workdir == "" {
		return nil
	}
	return &workdir
}
