package validator

import (
	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/protocol/normalized"
	"github.com/agent-smith/internal/provider"
)

func ValidateAndMergeResponse(req normalized.ResponseRequest, route config.RouteConfig) (*provider.ResponseRequest, error) {
	maxTokens, err := resolveInt(req.MaxOutputTokens, route.MaxTokens, "max_output_tokens")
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

	tools := make([]provider.ResponseTool, 0, len(req.Tools))
	for _, tool := range req.Tools {
		rt := provider.ResponseTool{
			Type:        tool.Type,
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
		}
		if len(tool.Function.Parameters) > 0 {
			rt.Parameters = append([]byte(nil), tool.Function.Parameters...)
		}
		tools = append(tools, rt)
	}

	var toolChoice []byte
	if len(req.ToolChoice) > 0 {
		toolChoice = append([]byte(nil), req.ToolChoice...)
	}

	var input []byte
	if len(req.Input) > 0 {
		input = append([]byte(nil), req.Input...)
	}

	return &provider.ResponseRequest{
		RequestID:          req.RequestId,
		TenantID:           req.TenantID,
		RouteID:            req.RouteID,
		Model:              route.Primary,
		Stream:             req.Stream,
		Instructions:       req.Instructions,
		Input:              input,
		Tools:              tools,
		ToolChoice:         toolChoice,
		Store:              req.Store,
		PreviousResponseID: req.PreviousResponseID,
		Params: provider.ResponseValidatedParams{
			MaxOutputTokens:  maxTokens,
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
