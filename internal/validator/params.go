package validator

import (
	"fmt"

	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/protocol/normalized"
	"github.com/agent-smith/internal/provider"
)

type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid parameter %q: %s", e.Field, e.Reason)
}

func ValidateAndMerge(req normalized.ChatRequest, route config.RouteConfig) (*provider.CompletionRequest, error) {
	maxTokens, err := resolveInt(req.MaxTokens, route.MaxTokens, "max_tokens")
	if err != nil {
		return nil, err
	}
	temperature, err := resolveFloat(req.Temperature, route.Temperature, "temperature")
	if err != nil {
		return nil, err
	}
	topP, err := resolveFloat(req.TopP, route.TopP, "top_p")
	if err != nil {
		return nil, err
	}
	topK, err := resolveInt(req.TopK, route.TopK, "top_k")
	if err != nil {
		return nil, err
	}
	presence, err := resolveFloat(req.PresencePenalty, route.PresencePenalty, "presence_penalty")
	if err != nil {
		return nil, err
	}
	frequency, err := resolveFloat(req.FrequencyPenalty, route.FrequencyPenalty, "frequency_penalty")
	if err != nil {
		return nil, err
	}

	stop := req.Stop
	if len(stop) == 0 && len(route.StopSequences) > 0 {
		stop = append([]string(nil), route.StopSequences...)
	}

	reasoning := req.ReasoningEffort
	if reasoning == "" {
		reasoning = route.ReasoningEffort
	}

	messages := make([]provider.Message, len(req.Messages))
	for i, msg := range req.Messages {
		messages[i] = mapMessage(msg)
	}

	tools := make([]provider.Tool, len(req.Tools))
	for i, tool := range req.Tools {
		tools[i] = provider.Tool{
			Type: tool.Type,
			Function: provider.Function{
				Name:        tool.Function.Name,
				Description: tool.Function.Description,
				Parameters:  append([]byte(nil), tool.Function.Parameters...),
			},
		}
	}

	var toolChoice []byte
	if len(req.ToolChoice) > 0 {
		toolChoice = append([]byte(nil), req.ToolChoice...)
	}

	return &provider.CompletionRequest{
		RequestID:         req.RequestId,
		TenantID:          req.TenantID,
		RouteID:           req.RouteID,
		Model:             route.Primary,
		Messages:          messages,
		Tools:             tools,
		ToolChoice:        toolChoice,
		ParallelToolCalls: req.ParallelToolCalls,
		Params: provider.ValidatedParams{
			MaxTokens:        maxTokens,
			Temperature:      temperature,
			TopP:             topP,
			TopK:             topK,
			PresencePenalty:  presence,
			FrequencyPenalty: frequency,
			Stop:             stop,
			ReasoningEffort:  reasoning,
		},
	}, nil
}

func resolveFloat(clientVal *float64, cfg *config.FloatParamConfig, field string) (*float64, error) {
	if clientVal != nil {
		if cfg != nil {
			if cfg.Min != 0 && *clientVal < cfg.Min {
				return nil, &ValidationError{Field: field, Reason: fmt.Sprintf("%.2f is below minimum %.2f", *clientVal, cfg.Min)}
			}
			if cfg.Max != 0 && *clientVal > cfg.Max {
				return nil, &ValidationError{Field: field, Reason: fmt.Sprintf("%.2f exceeds maximum %.2f", *clientVal, cfg.Max)}
			}
		}
		return clientVal, nil
	}
	if cfg != nil {
		v := cfg.Default
		return &v, nil
	}
	return nil, nil
}

func resolveInt(clientVal *int, cfg *config.IntParamConfig, field string) (*int, error) {
	if clientVal != nil {
		if cfg != nil {
			if cfg.Min != 0 && *clientVal < cfg.Min {
				return nil, &ValidationError{Field: field, Reason: fmt.Sprintf("%d is below minimum %d", *clientVal, cfg.Min)}
			}
			if cfg.Max != 0 && *clientVal > cfg.Max {
				return nil, &ValidationError{Field: field, Reason: fmt.Sprintf("%d exceeds maximum %d", *clientVal, cfg.Max)}
			}
		}
		return clientVal, nil
	}
	if cfg != nil {
		v := cfg.Default
		return &v, nil
	}
	return nil, nil
}

func mapMessage(msg normalized.Message) provider.Message {
	out := provider.Message{
		Role:       msg.Role,
		Content:    msg.Content,
		ToolCallID: msg.ToolCallID,
		Name:       msg.Name,
	}
	if len(msg.ToolCalls) > 0 {
		out.ToolCalls = make([]provider.ToolCall, len(msg.ToolCalls))
		for i, tc := range msg.ToolCalls {
			out.ToolCalls[i] = provider.ToolCall{
				ID:   tc.ID,
				Type: tc.Type,
				Function: provider.FunctionCall{
					Name:      tc.Function.Name,
					Arguments: tc.Function.Arguments,
				},
			}
		}
	}
	return out
}
