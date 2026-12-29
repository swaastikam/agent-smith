package validator_test

import (
	"testing"

	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/protocol/normalized"
	"github.com/agent-smith/internal/validator"
)

func floatPtr(v float64) *float64 { return &v }
func intPtr(v int) *int           { return &v }

func TestValidateAndMerge_TemperatureWithinBounds(t *testing.T) {
	req := normalized.ChatRequest{Temperature: floatPtr(0.7)}
	route := config.RouteConfig{
		Primary:     "gpt-4o",
		Temperature: &config.FloatParamConfig{Default: 0.5, Min: 0.0, Max: 1.0},
	}

	out, err := validator.ValidateAndMerge(req, route)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Params.Temperature == nil || *out.Params.Temperature != 0.7 {
		t.Fatalf("expected temperature 0.7, got %v", out.Params.Temperature)
	}
}

func TestValidateAndMerge_TemperatureAboveMax(t *testing.T) {
	req := normalized.ChatRequest{Temperature: floatPtr(1.5)}
	route := config.RouteConfig{
		Primary:     "gpt-4o",
		Temperature: &config.FloatParamConfig{Max: 1.0},
	}

	_, err := validator.ValidateAndMerge(req, route)
	if err == nil {
		t.Fatal("expected validation error")
	}
	var validationErr *validator.ValidationError
	if !asValidation(err, &validationErr) || validationErr.Field != "temperature" {
		t.Fatalf("expected temperature validation error, got %v", err)
	}
}

func TestValidateAndMerge_TemperatureBelowMin(t *testing.T) {
	req := normalized.ChatRequest{Temperature: floatPtr(-0.1)}
	route := config.RouteConfig{
		Primary:     "gpt-4o",
		Temperature: &config.FloatParamConfig{Min: 0.1, Max: 2.0},
	}

	_, err := validator.ValidateAndMerge(req, route)
	if err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateAndMerge_TemperatureDefault(t *testing.T) {
	req := normalized.ChatRequest{}
	route := config.RouteConfig{
		Primary:     "gpt-4o",
		Temperature: &config.FloatParamConfig{Default: 0.7},
	}

	out, err := validator.ValidateAndMerge(req, route)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Params.Temperature == nil || *out.Params.Temperature != 0.7 {
		t.Fatalf("expected default 0.7, got %v", out.Params.Temperature)
	}
}

func TestValidateAndMerge_MaxTokensAboveCap(t *testing.T) {
	req := normalized.ChatRequest{MaxTokens: intPtr(5000)}
	route := config.RouteConfig{
		Primary:   "gpt-4o",
		MaxTokens: &config.IntParamConfig{Max: 4096},
	}
	_, err := validator.ValidateAndMerge(req, route)
	if err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateAndMerge_ModelUsesRoutePrimary(t *testing.T) {
	req := normalized.ChatRequest{Model: "gpt-banana"}
	route := config.RouteConfig{Primary: "gpt-4o"}
	out, err := validator.ValidateAndMerge(req, route)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Model != "gpt-4o" {
		t.Fatalf("expected gpt-4o, got %s", out.Model)
	}
}

func TestValidateAndMerge_TopKAccepted(t *testing.T) {
	req := normalized.ChatRequest{TopK: intPtr(50)}
	route := config.RouteConfig{Primary: "gpt-4o"}
	out, err := validator.ValidateAndMerge(req, route)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Params.TopK == nil || *out.Params.TopK != 50 {
		t.Fatalf("expected top_k 50, got %v", out.Params.TopK)
	}
}

func TestValidateAndMerge_PassesToolFields(t *testing.T) {
	parallel := true
	req := normalized.ChatRequest{
		Tools: []normalized.Tool{{
			Type: "function",
			Function: normalized.Function{
				Name:        "get_weather",
				Description: "Get weather",
				Parameters:  []byte(`{"type":"object"}`),
			},
		}},
		ToolChoice:        []byte(`"auto"`),
		ParallelToolCalls: &parallel,
		Messages: []normalized.Message{
			{Role: "user", Content: "hi"},
			{
				Role: "assistant",
				ToolCalls: []normalized.ToolCall{{
					ID:   "call_1",
					Type: "function",
					Function: normalized.FunctionCall{
						Name:      "get_weather",
						Arguments: `{"location":"Boston"}`,
					},
				}},
			},
			{Role: "tool", ToolCallID: "call_1", Content: `{"temp":72}`},
		},
	}
	route := config.RouteConfig{Primary: "gpt-4o"}

	out, err := validator.ValidateAndMerge(req, route)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Tools) != 1 || out.Tools[0].Function.Name != "get_weather" {
		t.Fatalf("tools = %+v", out.Tools)
	}
	if string(out.ToolChoice) != `"auto"` {
		t.Fatalf("tool_choice = %s", out.ToolChoice)
	}
	if out.ParallelToolCalls == nil || !*out.ParallelToolCalls {
		t.Fatal("expected parallel_tool_calls true")
	}
	if len(out.Messages[1].ToolCalls) != 1 || out.Messages[1].ToolCalls[0].ID != "call_1" {
		t.Fatalf("assistant tool_calls = %+v", out.Messages[1].ToolCalls)
	}
	if out.Messages[2].Role != "tool" || out.Messages[2].ToolCallID != "call_1" {
		t.Fatalf("tool message = %+v", out.Messages[2])
	}
}

func asValidation(err error, target **validator.ValidationError) bool {
	validationErr, ok := err.(*validator.ValidationError)
	if !ok {
		return false
	}
	*target = validationErr
	return true
}
