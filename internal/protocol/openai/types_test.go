package openai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUnmarshalToolCallRequestPreservesArgumentsString(t *testing.T) {
	path := filepath.Join("..", "..", "..", "testdata", "openai", "tool_call_request.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	var req ChatCompletionRequest
	if err := json.Unmarshal(data, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if len(req.Tools) != 1 {
		t.Fatalf("tools len = %d, want 1", len(req.Tools))
	}
	if req.Tools[0].Function.Name != "get_weather" {
		t.Fatalf("function name = %q, want get_weather", req.Tools[0].Function.Name)
	}
	if len(req.Tools[0].Function.Parameters) == 0 {
		t.Fatal("expected parameters raw JSON")
	}
}

func TestUnmarshalAssistantToolCallsPreservesArgumentsString(t *testing.T) {
	raw := `{
		"model": "gpt-4o",
		"messages": [
			{
				"role": "assistant",
				"content": null,
				"tool_calls": [{
					"id": "call_abc",
					"type": "function",
					"function": {
						"name": "get_weather",
						"arguments": "{\"location\":\"Boston\"}"
					}
				}]
			}
		]
	}`

	var req ChatCompletionRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	args := req.Messages[0].ToolCalls[0].Function.Arguments
	if args != `{"location":"Boston"}` {
		t.Fatalf("arguments = %q, want raw JSON string", args)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(args), &parsed); err != nil {
		t.Fatalf("arguments should be valid JSON string: %v", err)
	}
}
