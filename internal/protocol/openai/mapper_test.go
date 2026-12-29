package openai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/agent-smith/internal/protocol/normalized"
)

func TestToNormalizedPreservesToolFields(t *testing.T) {
	path := filepath.Join("..", "..", "..", "testdata", "openai", "tool_call_request.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	var req ChatCompletionRequest
	if err := json.Unmarshal(data, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if err := ValidateRequest(req); err != nil {
		t.Fatalf("validate: %v", err)
	}

	normalizedReq := ToNormalized(req, RequestMeta{RequestId: "req-1", TenantID: "acme", RouteID: "premium"})
	if len(normalizedReq.Tools) != 1 {
		t.Fatalf("tools len = %d, want 1", len(normalizedReq.Tools))
	}
	if normalizedReq.Tools[0].Function.Name != "get_weather" {
		t.Fatalf("tool name = %q", normalizedReq.Tools[0].Function.Name)
	}
	if len(normalizedReq.ToolChoice) == 0 {
		t.Fatal("expected tool_choice bytes")
	}
}

func TestFromNormalizedPreservesToolCalls(t *testing.T) {
	path := filepath.Join("..", "..", "..", "testdata", "openai", "tool_call_response.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	var golden ChatCompletionResponse
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatalf("unmarshal golden: %v", err)
	}

	goldenChoice := golden.Choices[0]
	normalizedResp := normalized.ChatResponse{
		RequestId:    "req-1",
		FinishReason: goldenChoice.FinishReason,
		ToolCalls: []normalized.ToolCall{
			{
				ID:   goldenChoice.Message.ToolCalls[0].ID,
				Type: goldenChoice.Message.ToolCalls[0].Type,
				Function: normalized.FunctionCall{
					Name:      goldenChoice.Message.ToolCalls[0].Function.Name,
					Arguments: goldenChoice.Message.ToolCalls[0].Function.Arguments,
				},
			},
		},
	}

	resp := FromNormalized(normalizedResp, "req-1", "gpt-4o")
	got := resp.Choices[0].Message.ToolCalls[0].Function.Arguments
	want := goldenChoice.Message.ToolCalls[0].Function.Arguments
	if got != want {
		t.Fatalf("arguments = %q, want %q", got, want)
	}
}

func TestRoundTripToolCallHistory(t *testing.T) {
	raw := `{
		"model": "gpt-4o",
		"messages": [
			{"role": "user", "content": "weather?"},
			{
				"role": "assistant",
				"content": null,
				"tool_calls": [{
					"id": "call_1",
					"type": "function",
					"function": {"name": "get_weather", "arguments": "{\"location\":\"Boston\"}"}
				}]
			},
			{"role": "tool", "tool_call_id": "call_1", "content": "72F and sunny"}
		],
		"tools": [{
			"type": "function",
			"function": {
				"name": "get_weather",
				"parameters": {"type": "object", "properties": {"location": {"type": "string"}}}
			}
		}]
	}`

	var req ChatCompletionRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if err := ValidateRequest(req); err != nil {
		t.Fatalf("validate: %v", err)
	}

	normalizedReq := ToNormalized(req, RequestMeta{RequestId: "r1"})
	if len(normalizedReq.Messages) != 3 {
		t.Fatalf("messages len = %d", len(normalizedReq.Messages))
	}
	if normalizedReq.Messages[1].ToolCalls[0].Function.Arguments != `{"location":"Boston"}` {
		t.Fatalf("assistant tool arguments corrupted")
	}
	if normalizedReq.Messages[2].ToolCallID != "call_1" {
		t.Fatalf("tool message id = %q", normalizedReq.Messages[2].ToolCallID)
	}
}
