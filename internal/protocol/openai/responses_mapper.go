package openai

import (
	"encoding/json"
	"fmt"

	"github.com/agent-smith/internal/protocol/normalized"
)

// ValidateResponsesRequest checks Responses API request shape before normalization.
func ValidateResponsesRequest(req CreateResponseRequest) error {
	if req.Model == "" {
		return fmt.Errorf("model is required")
	}
	if len(req.Input) == 0 {
		return fmt.Errorf("input is required")
	}

	messages, err := parseInputToMessages(req.Input)
	if err != nil {
		return err
	}
	if len(messages) == 0 && req.Instructions == "" {
		return fmt.Errorf("input cannot be empty")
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

// ResponsesToResponseRequest maps a Responses request into the internal Response envelope.
func ResponsesToResponseRequest(req CreateResponseRequest, meta RequestMeta) (normalized.ResponseRequest, error) {
	out := normalized.ResponseRequest{
		RequestId:          meta.RequestId,
		TenantID:           meta.TenantID,
		RouteID:            meta.RouteID,
		Model:              req.Model,
		Stream:             req.Stream,
		Instructions:       req.Instructions,
		Store:              req.Store,
		PreviousResponseID: req.PreviousResponseID,
		MaxOutputTokens:    req.MaxOutputTokens,
		Temperature:        req.Temperature,
		TopP:               req.TopP,
		Tools:              make([]normalized.Tool, 0, len(req.Tools)),
	}

	if len(req.Input) > 0 {
		out.Input = append([]byte(nil), req.Input...)
	}
	if len(req.ToolChoice) > 0 {
		out.ToolChoice = append([]byte(nil), req.ToolChoice...)
	}
	for _, tool := range req.Tools {
		out.Tools = append(out.Tools, mapTool(tool))
	}

	return out, nil
}

// ResponsesToNormalized maps a Responses request into ChatRequest (legacy tests).
func ResponsesToNormalized(req CreateResponseRequest, meta RequestMeta) (normalized.ChatRequest, error) {
	out := normalized.ChatRequest{
		RequestId: meta.RequestId,
		TenantID:  meta.TenantID,
		RouteID:   meta.RouteID,
		Model:     req.Model,
		Tools:     make([]normalized.Tool, 0, len(req.Tools)),
	}

	if len(req.ToolChoice) > 0 {
		out.ToolChoice = append([]byte(nil), req.ToolChoice...)
	}

	if req.Instructions != "" {
		out.Messages = append(out.Messages, normalized.Message{
			Role:    "system",
			Content: req.Instructions,
		})
	}

	inputMessages, err := parseInputToMessages(req.Input)
	if err != nil {
		return normalized.ChatRequest{}, err
	}
	out.Messages = append(out.Messages, inputMessages...)

	for _, tool := range req.Tools {
		out.Tools = append(out.Tools, mapTool(tool))
	}

	return out, nil
}

func parseInputToMessages(raw json.RawMessage) ([]normalized.Message, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	var inputString string
	if err := json.Unmarshal(raw, &inputString); err == nil {
		if inputString == "" {
			return nil, nil
		}
		return []normalized.Message{{
			Role:    "user",
			Content: inputString,
		}}, nil
	}

	var items []InputItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("input must be a string or array of items")
	}

	messages := make([]normalized.Message, 0, len(items))
	for i, item := range items {
		msg, err := inputItemToMessage(item, i+1)
		if err != nil {
			return nil, err
		}
		messages = append(messages, msg)
	}
	return messages, nil
}

func inputItemToMessage(item InputItem, index int) (normalized.Message, error) {
	switch item.Type {
	case "message":
		content, err := parseInputContent(item.Content)
		if err != nil {
			return normalized.Message{}, fmt.Errorf("input[%d].content: %w", index, err)
		}
		if item.Role == "" {
			return normalized.Message{}, fmt.Errorf("input[%d].role is required for message items", index)
		}
		if content == "" {
			return normalized.Message{}, fmt.Errorf("input[%d].content is required for message items", index)
		}
		return normalized.Message{
			Role:    item.Role,
			Content: content,
		}, nil
	case "function_call_output":
		if item.CallID == "" {
			return normalized.Message{}, fmt.Errorf("input[%d].call_id is required for function_call_output items", index)
		}
		if item.Output == "" {
			return normalized.Message{}, fmt.Errorf("input[%d].output is required for function_call_output items", index)
		}
		return normalized.Message{
			Role:       "tool",
			ToolCallID: item.CallID,
			Content:    item.Output,
		}, nil
	default:
		return normalized.Message{}, fmt.Errorf("input[%d].type %q is not supported", index, item.Type)
	}
}

func parseInputContent(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, nil
	}

	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", fmt.Errorf("must be a string or content parts array")
	}
	var out string
	for _, p := range parts {
		if p.Text != "" {
			out += p.Text
		}
	}
	return out, nil
}

// FromResponseResponse maps an internal Responses result to OpenAI Responses JSON.
func FromResponseResponse(resp normalized.ResponseResponse, requestID, fallbackModel string) Response {
	output := make([]OutputItem, 0, len(resp.Output))
	for _, item := range resp.Output {
		out := OutputItem{
			Type:      item.Type,
			Role:      item.Role,
			CallID:    item.CallID,
			Name:      item.Name,
			Arguments: item.Arguments,
		}
		if len(item.Content) > 0 {
			out.Content = make([]ContentPart, 0, len(item.Content))
			for _, part := range item.Content {
				out.Content = append(out.Content, ContentPart{
					Type: part.Type,
					Text: part.Text,
				})
			}
		}
		output = append(output, out)
	}

	id := resp.ID
	if id == "" {
		id = "resp_" + requestID
	}
	status := resp.Status
	if status == "" {
		status = "completed"
	}
	model := fallbackModel
	if resp.Model != "" {
		model = resp.Model
	}
	createdAt := resp.CreatedAt
	if createdAt == 0 {
		createdAt = 0 // handler may set if needed
	}

	var usage *ResponseUsage
	if resp.UsagePresent || resp.InputTokens > 0 || resp.OutputTokens > 0 {
		usage = &ResponseUsage{
			InputTokens:  resp.InputTokens,
			OutputTokens: resp.OutputTokens,
			TotalTokens:  resp.InputTokens + resp.OutputTokens,
		}
	}

	return Response{
		Id:        id,
		Object:    "response",
		CreatedAt: createdAt,
		Status:    status,
		Model:     model,
		Output:    output,
		Usage:     usage,
	}
}

// FromNormalizedToResponse maps ChatResponse to Responses JSON (legacy stub path).
func FromNormalizedToResponse(resp normalized.ChatResponse, requestID, model string) Response {
	output := make([]OutputItem, 0, 1+len(resp.ToolCalls))

	if resp.Content != "" {
		output = append(output, OutputItem{
			Type: "message",
			Role: "assistant",
			Content: []ContentPart{{
				Type: "output_text",
				Text: resp.Content,
			}},
		})
	}

	for _, tc := range resp.ToolCalls {
		output = append(output, OutputItem{
			Type:      "function_call",
			CallID:    tc.ID,
			Name:      tc.Function.Name,
			Arguments: tc.Function.Arguments,
		})
	}

	return Response{
		Id:     "resp_" + requestID,
		Object: "response",
		Status: "completed",
		Model:  model,
		Output: output,
	}
}
