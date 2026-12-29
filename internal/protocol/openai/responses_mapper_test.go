package openai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/agent-smith/internal/protocol/normalized"
)

func TestValidateResponsesRequestBasic(t *testing.T) {
	req := loadResponsesFixture(t, "responses_basic.json")
	if err := ValidateResponsesRequest(req); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestValidateResponsesRequestInvalid(t *testing.T) {
	req := loadResponsesFixture(t, "responses_invalid.json")
	if err := ValidateResponsesRequest(req); err == nil {
		t.Fatal("expected validation error for empty input")
	}
}

func TestValidateResponsesRequestAllowsStream(t *testing.T) {
	req := loadResponsesFixture(t, "responses_basic.json")
	req.Stream = true
	if err := ValidateResponsesRequest(req); err != nil {
		t.Fatalf("stream should be allowed: %v", err)
	}
}

func TestResponsesToResponseRequestPreservesInput(t *testing.T) {
	req := loadResponsesFixture(t, "responses_basic.json")
	normalizedReq, err := ResponsesToResponseRequest(req, RequestMeta{RequestId: "r1", TenantID: "acme"})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	var input string
	if err := json.Unmarshal(normalizedReq.Input, &input); err != nil || input != "hello" {
		t.Fatalf("input = %s", normalizedReq.Input)
	}
}

func TestFromResponseResponseUsesUpstreamID(t *testing.T) {
	resp := FromResponseResponse(normalized.ResponseResponse{
		ID:     "resp_upstream",
		Status: "completed",
		Output: []normalized.ResponseItem{{
			Type: "message",
			Role: "assistant",
			Content: []normalized.ResponseContentPart{{
				Type: "output_text",
				Text: "hi",
			}},
		}},
		UsagePresent: true,
		InputTokens:  1,
		OutputTokens: 2,
	}, "req-1", "gpt-4o")
	if resp.Id != "resp_upstream" {
		t.Fatalf("id = %q", resp.Id)
	}
	if resp.Usage == nil || resp.Usage.InputTokens != 1 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
}

func TestResponsesToNormalizedStringInput(t *testing.T) {
	req := loadResponsesFixture(t, "responses_basic.json")
	normalizedReq, err := ResponsesToNormalized(req, RequestMeta{RequestId: "r1", TenantID: "acme"})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(normalizedReq.Messages) != 1 || normalizedReq.Messages[0].Role != "user" {
		t.Fatalf("messages = %+v", normalizedReq.Messages)
	}
}

func TestResponsesToNormalizedToolRequest(t *testing.T) {
	req := loadResponsesFixture(t, "responses_tool_request.json")
	normalizedReq, err := ResponsesToNormalized(req, RequestMeta{RequestId: "r1"})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(normalizedReq.Tools) != 1 {
		t.Fatalf("tools len = %d", len(normalizedReq.Tools))
	}
}

func TestResponsesToNormalizedInputItems(t *testing.T) {
	req := loadResponsesFixture(t, "responses_input_items.json")
	normalizedReq, err := ResponsesToNormalized(req, RequestMeta{RequestId: "r1"})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(normalizedReq.Messages) != 3 {
		t.Fatalf("messages len = %d, want 3 (system + user + tool)", len(normalizedReq.Messages))
	}
	if normalizedReq.Messages[0].Role != "system" {
		t.Fatalf("first message role = %q", normalizedReq.Messages[0].Role)
	}
	if normalizedReq.Messages[2].Role != "tool" || normalizedReq.Messages[2].ToolCallID != "call_weather_001" {
		t.Fatalf("tool message = %+v", normalizedReq.Messages[2])
	}
}

func TestFromNormalizedToResponseToolCall(t *testing.T) {
	golden := loadResponsesGolden(t, "responses_tool_response.json")
	normalizedResp := normalizedToolResponseFromGolden(golden)

	resp := FromNormalizedToResponse(normalizedResp, "req-1", "gpt-4o")
	if len(resp.Output) != 1 {
		t.Fatalf("output len = %d", len(resp.Output))
	}
	got := resp.Output[0]
	want := golden.Output[0]
	if got.Type != "function_call" {
		t.Fatalf("type = %q", got.Type)
	}
	if got.Arguments != want.Arguments {
		t.Fatalf("arguments = %q, want %q", got.Arguments, want.Arguments)
	}
}

func loadResponsesFixture(t *testing.T, name string) CreateResponseRequest {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "openai", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var req CreateResponseRequest
	if err := json.Unmarshal(data, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return req
}

func loadResponsesGolden(t *testing.T, name string) Response {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "openai", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var resp Response
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return resp
}

func normalizedToolResponseFromGolden(golden Response) normalized.ChatResponse {
	item := golden.Output[0]
	return normalized.ChatResponse{
		RequestId:    "req-1",
		FinishReason: "tool_calls",
		ToolCalls: []normalized.ToolCall{{
			ID:   item.CallID,
			Type: "function",
			Function: normalized.FunctionCall{
				Name:      item.Name,
				Arguments: item.Arguments,
			},
		}},
	}
}
