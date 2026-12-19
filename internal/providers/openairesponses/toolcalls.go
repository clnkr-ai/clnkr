package openairesponses

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/clnkr-ai/clnkr/internal/core/protocol"
	"github.com/clnkr-ai/clnkr/internal/core/transcript"
	"github.com/clnkr-ai/clnkr/internal/providers/openaiwire"
)

type toolCallResponseParts struct {
	calls      []outputItem
	text       string
	replay     []transcript.ProviderReplayItem
	rawBody    string
	usage      protocol.Usage
	protocolOK bool
}

func parseToolCallResponse(respBody []byte) (protocol.Response, error) {
	apiResp, err := unmarshalResponse(respBody)
	if err != nil {
		return protocol.Response{}, err
	}
	if err := failedResponseError(apiResp); err != nil {
		return protocol.Response{}, err
	}

	parts, err := collectToolCallResponseParts(apiResp, string(respBody))
	if err != nil {
		return protocol.Response{}, err
	}
	if len(parts.calls) > 0 {
		return responseFromFunctionCalls(parts), nil
	}
	return responseFromToolCallText(parts)
}

func collectToolCallResponseParts(apiResp response, rawBody string) (toolCallResponseParts, error) {
	parts := toolCallResponseParts{
		rawBody: rawBody,
		usage: protocol.Usage{
			InputTokens:  apiResp.Usage.InputTokens,
			OutputTokens: apiResp.Usage.OutputTokens,
		},
		replay: make([]transcript.ProviderReplayItem, 0),
	}
	var text strings.Builder

	for _, item := range apiResp.Output {
		switch item.Type {
		case "function_call":
			parts.calls = append(parts.calls, item)
		case "message":
			if item.Role != "assistant" {
				continue
			}
			for _, content := range item.Content {
				switch content.Type {
				case "output_text":
					text.WriteString(content.Text)
				case "refusal":
					if strings.TrimSpace(content.Refusal) != "" {
						return toolCallResponseParts{}, fmt.Errorf(
							"tool-call refusal: %s",
							content.Refusal,
						)
					}
				}
			}
		default:
			if len(item.Raw) > 0 {
				parts.replay = append(parts.replay, transcript.ProviderReplayItem{
					Provider:    replayProvider,
					ProviderAPI: replayProviderAPI,
					Type:        item.Type,
					JSON:        append(json.RawMessage(nil), item.Raw...),
				})
			}
		}
	}

	parts.text = text.String()
	if len(parts.calls) > 0 && strings.TrimSpace(parts.text) != "" {
		parts.protocolOK = false
		return parts, nil
	}
	parts.protocolOK = true
	return parts, nil
}

func responseFromFunctionCalls(parts toolCallResponseParts) protocol.Response {
	if !parts.protocolOK {
		return protocol.Response{
			Raw:   parts.rawBody,
			Usage: parts.usage,
			ProtocolErr: fmt.Errorf(
				"%w: mixed bash tool call and structured text",
				protocol.ErrInvalidJSON,
			),
		}
	}

	actions := make([]protocol.BashAction, 0, len(parts.calls))
	toolCalls := make([]transcript.BashToolCall, 0, len(parts.calls))
	for _, item := range parts.calls {
		action, call, err := turnFromFunctionCall(item)
		if err != nil {
			return protocol.Response{Raw: parts.rawBody, Usage: parts.usage, ProtocolErr: err}
		}
		actions = append(actions, action)
		toolCalls = append(toolCalls, call)
	}
	return protocol.Response{
		Turn:           &protocol.ActTurn{Bash: protocol.BashBatch{Commands: actions}},
		Raw:            parts.rawBody,
		Usage:          parts.usage,
		BashToolCalls:  toolCalls,
		ProviderReplay: parts.replay,
	}
}

func responseFromToolCallText(parts toolCallResponseParts) (protocol.Response, error) {
	if strings.TrimSpace(parts.text) == "" {
		return protocol.Response{}, fmt.Errorf(
			"tool-call response: no usable output_text or bash tool call",
		)
	}
	turn, err := openaiwire.ParseProviderTurn(parts.text)
	if err != nil {
		return protocol.Response{Raw: parts.text, Usage: parts.usage, ProtocolErr: err}, nil
	}
	if _, ok := turn.(*protocol.ActTurn); ok {
		return protocol.Response{
			Raw:   parts.text,
			Usage: parts.usage,
			ProtocolErr: fmt.Errorf(
				"%w: tool-call mode does not accept text act turns",
				protocol.ErrInvalidJSON,
			),
		}, nil
	}
	if _, err := protocol.CanonicalTurnJSON(turn); err != nil {
		return protocol.Response{}, fmt.Errorf("canonicalize tool-call payload: %w", err)
	}
	return protocol.Response{Turn: turn, Raw: parts.text, Usage: parts.usage}, nil
}

func turnFromFunctionCall(item outputItem) (protocol.BashAction, transcript.BashToolCall, error) {
	if strings.TrimSpace(item.CallID) == "" {
		return protocol.BashAction{}, transcript.BashToolCall{}, fmt.Errorf(
			"%w: bash tool call missing call_id",
			protocol.ErrInvalidJSON,
		)
	}
	if item.Name != "bash" {
		return protocol.BashAction{}, transcript.BashToolCall{}, fmt.Errorf(
			"%w: unsupported tool %q",
			protocol.ErrInvalidJSON,
			item.Name,
		)
	}
	var args struct {
		Command string  `json:"command"`
		Workdir *string `json:"workdir"`
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(item.Arguments), &fields); err != nil {
		return protocol.BashAction{}, transcript.BashToolCall{}, fmt.Errorf(
			"%w: malformed bash tool arguments: %v",
			protocol.ErrInvalidJSON,
			err,
		)
	}
	if _, ok := fields["workdir"]; !ok {
		return protocol.BashAction{}, transcript.BashToolCall{}, fmt.Errorf(
			"%w: bash tool arguments missing workdir",
			protocol.ErrInvalidJSON,
		)
	}
	dec := json.NewDecoder(strings.NewReader(item.Arguments))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return protocol.BashAction{}, transcript.BashToolCall{}, fmt.Errorf(
			"%w: malformed bash tool arguments: %v",
			protocol.ErrInvalidJSON,
			err,
		)
	}
	if strings.TrimSpace(args.Command) == "" {
		return protocol.BashAction{}, transcript.BashToolCall{}, protocol.ErrMissingCommand
	}
	call := transcript.BashToolCall{ID: item.CallID, Command: args.Command}
	action := protocol.BashAction{ID: item.CallID, Command: args.Command}
	if args.Workdir != nil {
		call.Workdir = *args.Workdir
		action.Workdir = *args.Workdir
	}
	return action, call, nil
}
