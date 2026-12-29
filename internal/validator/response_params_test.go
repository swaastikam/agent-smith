package validator_test

import (
	"encoding/json"
	"testing"

	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/protocol/normalized"
	"github.com/agent-smith/internal/validator"
)

func TestValidateAndMergeResponse_AppliesRoutePrimary(t *testing.T) {
	max := 512
	req := normalized.ResponseRequest{
		Model: "client-model",
		Input: json.RawMessage(`"hello"`),
	}
	route := config.RouteConfig{
		Provider: "openai",
		Primary:  "gpt-4o",
		MaxTokens: &config.IntParamConfig{
			Default: 1024,
			Max:     2048,
		},
	}

	out, err := validator.ValidateAndMergeResponse(req, route)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if out.Model != "gpt-4o" {
		t.Fatalf("model = %q", out.Model)
	}
	if out.Params.MaxOutputTokens == nil || *out.Params.MaxOutputTokens != 1024 {
		t.Fatalf("max_output_tokens = %+v", out.Params.MaxOutputTokens)
	}

	req.MaxOutputTokens = &max
	out, err = validator.ValidateAndMergeResponse(req, route)
	if err != nil {
		t.Fatalf("merge client override: %v", err)
	}
	if *out.Params.MaxOutputTokens != 512 {
		t.Fatalf("max_output_tokens = %d", *out.Params.MaxOutputTokens)
	}
}
