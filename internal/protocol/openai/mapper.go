package openai

import (
	"fmt"
	"time"

	"github.com/agent-smith/internal/protocol/normalized"
)

// RequestMeta carries transport context attached by middleware before normalization.
type RequestMeta struct {
	RequestId string
	TenantID  string
	RouteID   string
}

// ValidateRequest checks OpenAI chat completion request shape before normalization.
func ValidateRequest(req ChatCompletionRequest) error {
	if req.Model == "" {
		return fmt.Errorf("model is required")
	}
	if len(req.Messages) == 0 {
		return fmt.Errorf("messages cannot be empty")
	}

	for i, msg := range req.Messages {
		if !isValidMessageRole(msg.Role) {
			return fmt.Errorf("messages[%d].role is invalid", i+1)
		}
		if err := validateMessage(msg, i+1); err != nil {
			return err
		}
	}

	for i, tool := range req.Tools {
		if tool.Type != "function" {
			return fmt.Errorf("tools[%d].type must be function", i+1)
		}
		if tool.Function.Name == "" {
			return fmt.Errorf("tools[%d].function.name is required", i+1)
		}
	}

	return nil
}

func validateMessage(msg Message, index int) error {
	hasContent := msg.Content != nil && *msg.Content != ""
	hasToolCalls := len(msg.ToolCalls) > 0

	switch msg.Role {
	case "system", "user", "developer":
		if !hasContent {
			return fmt.Errorf("messages[%d].content is required", index)
		}
	case "assistant":
		if !hasContent && !hasToolCalls {
			return fmt.Errorf("messages[%d].content or tool_calls is required", index)
		}
	case "tool":
		if msg.ToolCallID == "" {
			return fmt.Errorf("messages[%d].tool_call_id is required", index)
		}
		if !hasContent {
			return fmt.Errorf("messages[%d].content is required", index)
		}
	}

	return nil
}

func isValidMessageRole(role string) bool {
	switch role {
	case "system", "user", "assistant", "tool", "developer":
		return true
	default:
		return false
	}
}

// ToNormalized maps an OpenAI request into the internal envelope.
func ToNormalized(req ChatCompletionRequest, meta RequestMeta) normalized.ChatRequest {
	out := normalized.ChatRequest{
		RequestId:         meta.RequestId,
		TenantID:          meta.TenantID,
		RouteID:           meta.RouteID,
		Model:             req.Model,
		Stream:            req.Stream,
		ParallelToolCalls: req.ParallelToolCalls,
		Messages:          make([]normalized.Message, 0, len(req.Messages)),
		Tools:             make([]normalized.Tool, 0, len(req.Tools)),
		MaxTokens:         req.MaxTokens,
		Temperature:       req.Temperature,
		TopP:              req.TopP,
		TopK:              req.TopK,
		PresencePenalty:   req.PresencePenalty,
		FrequencyPenalty:  req.FrequencyPenalty,
		Stop:              req.Stop,
		ReasoningEffort:   req.ReasoningEffort,
	}

	if len(req.ToolChoice) > 0 {
		out.ToolChoice = append([]byte(nil), req.ToolChoice...)
	}

	for _, msg := range req.Messages {
		out.Messages = append(out.Messages, mapMessage(msg))
	}
	for _, tool := range req.Tools {
		out.Tools = append(out.Tools, mapTool(tool))
	}

	return out
}

func mapMessage(msg Message) normalized.Message {
	out := normalized.Message{
		Role:       msg.Role,
		ToolCallID: msg.ToolCallID,
		Name:       msg.Name,
	}
	if msg.Content != nil {
		out.Content = *msg.Content
	}
	if len(msg.ToolCalls) > 0 {
		out.ToolCalls = make([]normalized.ToolCall, 0, len(msg.ToolCalls))
		for _, tc := range msg.ToolCalls {
			out.ToolCalls = append(out.ToolCalls, mapToolCall(tc))
		}
	}
	return out
}

func mapTool(tool Tool) normalized.Tool {
	out := normalized.Tool{
		Type: tool.Type,
		Function: normalized.Function{
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
		},
	}
	if len(tool.Function.Parameters) > 0 {
		out.Function.Parameters = append([]byte(nil), tool.Function.Parameters...)
	}
	return out
}

func mapToolCall(tc ToolCall) normalized.ToolCall {
	return normalized.ToolCall{
		ID:   tc.ID,
		Type: tc.Type,
		Function: normalized.FunctionCall{
			Name:      tc.Function.Name,
			Arguments: tc.Function.Arguments,
		},
	}
}

// FromNormalized maps an internal response back to OpenAI chat completion JSON.
func FromNormalized(resp normalized.ChatResponse, requestID, model string) ChatCompletionResponse {
	msg := Message{
		Role: "assistant",
	}
	if resp.Content != "" {
		content := resp.Content
		msg.Content = &content
	}
	if len(resp.ToolCalls) > 0 {
		msg.ToolCalls = make([]ToolCall, 0, len(resp.ToolCalls))
		for _, tc := range resp.ToolCalls {
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{
				ID:   tc.ID,
				Type: tc.Type,
				Function: FunctionCall{
					Name:      tc.Function.Name,
					Arguments: tc.Function.Arguments,
				},
			})
		}
	}

	finishReason := resp.FinishReason
	if finishReason == "" {
		finishReason = "stop"
	}

	responseModel := model
	if resp.Model != "" {
		responseModel = resp.Model
	}

	var usage *Usage
	if resp.InputTokens > 0 || resp.OutputTokens > 0 {
		usage = &Usage{
			PromptTokens:     resp.InputTokens,
			CompletionTokens: resp.OutputTokens,
			TotalTokens:      resp.InputTokens + resp.OutputTokens,
		}
	}

	return ChatCompletionResponse{
		Id:      "chatcmpl_" + requestID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   responseModel,
		Choices: []Choice{
			{
				Index:        0,
				Message:      msg,
				FinishReason: finishReason,
			},
		},
		Usage: usage,
	}
}
