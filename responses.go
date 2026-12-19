package clnkr

import "github.com/clnkr-ai/clnkr/internal/providers/openairesponses"

// ResponsesOptions configures an OpenAI Responses model without CLI defaults.
type ResponsesOptions = openairesponses.ResponsesOptions

// NewResponsesModel uses native Bash calls. Set Agent.ActProtocol to ActProtocolToolCalls.
func NewResponsesModel(opts ResponsesOptions) (Model, error) {
	m, err := openairesponses.NewValidated(opts)
	if err != nil {
		return nil, err
	}
	return m, nil
}
