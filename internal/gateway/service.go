package gateway

import (
	"context"
	"fmt"
	"time"

	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/protocol/normalized"
	"github.com/agent-smith/internal/provider"
	"github.com/agent-smith/internal/validator"
)

type resolvedResponse struct {
	responseReq  *provider.ResponseRequest
	providerName string
	model        string
	prov         provider.Provider
	rp           provider.ResponsesProvider
}

// TODO(responses-adapter): Optional text-only Responses→Messages translation for
// anthropic/gemini routes. See docs/adr/0008-responses-upstream.md.

func (s *Service) Respond(ctx context.Context, req normalized.ResponseRequest) (*normalized.ResponseResponse, error) {
	resolved, err := s.resolveResponse(req)
	if err != nil {
		return nil, err
	}

	s.emitResponseProviderRequestStarted(ctx, req, resolved)

	resp, err := resolved.rp.Respond(ctx, *resolved.responseReq)
	if err != nil {
		return nil, err
	}

	return mapResponseResult(req.RequestId, resp), nil
}

func (s *Service) RespondStream(ctx context.Context, req normalized.ResponseRequest) (*provider.StreamResponse, error) {
	resolved, err := s.resolveResponse(req)
	if err != nil {
		return nil, err
	}

	s.emitResponseProviderRequestStarted(ctx, req, resolved)

	streamResp, err := resolved.rp.RespondStream(ctx, *resolved.responseReq)
	if err != nil {
		return nil, err
	}
	if streamResp == nil {
		return nil, fmt.Errorf("provider %q returned nil stream response", resolved.providerName)
	}

	streamResp.Provider = resolved.providerName
	streamResp.Model = resolved.model
	return streamResp, nil
}

func (s *Service) GetResponse(ctx context.Context, tenantID, routeID, requestID, responseID string) (*normalized.ResponseResponse, error) {
	resolved, err := s.resolveResponseLifecycle(tenantID, routeID, requestID, responseID)
	if err != nil {
		return nil, err
	}

	lp, ok := resolved.prov.(provider.ResponseLifecycleProvider)
	if !ok {
		return nil, &provider.ResponsesNotSupportedError{Provider: resolved.providerName}
	}

	resp, err := lp.GetResponse(ctx, resolved.lifecycleReq)
	if err != nil {
		return nil, err
	}
	return mapResponseResult(requestID, resp), nil
}

func (s *Service) DeleteResponse(ctx context.Context, tenantID, routeID, requestID, responseID string) error {
	resolved, err := s.resolveResponseLifecycle(tenantID, routeID, requestID, responseID)
	if err != nil {
		return err
	}

	lp, ok := resolved.prov.(provider.ResponseLifecycleProvider)
	if !ok {
		return &provider.ResponsesNotSupportedError{Provider: resolved.providerName}
	}

	return lp.DeleteResponse(ctx, resolved.lifecycleReq)
}

type resolvedResponseLifecycle struct {
	providerName string
	prov         provider.Provider
	lifecycleReq provider.ResponseLifecycleRequest
}

func (s *Service) resolveResponseLifecycle(tenantID, routeID, requestID, responseID string) (*resolvedResponseLifecycle, error) {
	tenant, ok := s.resolved.Tenants[tenantID]
	if !ok {
		return nil, fmt.Errorf("tenant %q not found in resolved config", tenantID)
	}
	route, ok := tenant.Routes[routeID]
	if !ok {
		return nil, fmt.Errorf("route %q not found for tenant %q", routeID, tenantID)
	}

	creds, ok := tenant.ProviderKeys[route.Provider]
	if !ok {
		return nil, fmt.Errorf("no credentials configured for provider %q (tenant %q)", route.Provider, tenantID)
	}

	prov, ok := s.registry.Get(route.Provider)
	if !ok {
		return nil, fmt.Errorf("provider %q is not registered", route.Provider)
	}

	return &resolvedResponseLifecycle{
		providerName: route.Provider,
		prov:         prov,
		lifecycleReq: provider.ResponseLifecycleRequest{
			RequestID:  requestID,
			ResponseID: responseID,
			APIKey:     creds.APIKey,
			BaseURL:    creds.BaseURL,
			APIVersion: creds.APIVersion,
		},
	}, nil
}

func (s *Service) resolveResponse(req normalized.ResponseRequest) (*resolvedResponse, error) {
	tenant, ok := s.resolved.Tenants[req.TenantID]
	if !ok {
		return nil, fmt.Errorf("tenant %q not found in resolved config", req.TenantID)
	}
	route, ok := tenant.Routes[req.RouteID]
	if !ok {
		return nil, fmt.Errorf("route %q not found for tenant %q", req.RouteID, req.TenantID)
	}

	responseReq, err := validator.ValidateAndMergeResponse(req, route)
	if err != nil {
		return nil, err
	}

	creds, ok := tenant.ProviderKeys[route.Provider]
	if !ok {
		return nil, fmt.Errorf("no credentials configured for provider %q (tenant %q)", route.Provider, req.TenantID)
	}
	responseReq.APIKey = creds.APIKey
	responseReq.BaseURL = creds.BaseURL
	responseReq.APIVersion = creds.APIVersion

	prov, ok := s.registry.Get(route.Provider)
	if !ok {
		return nil, fmt.Errorf("provider %q is not registered", route.Provider)
	}

	rp, ok := prov.(provider.ResponsesProvider)
	if !ok {
		return nil, &provider.ResponsesNotSupportedError{Provider: route.Provider}
	}

	return &resolvedResponse{
		responseReq:  responseReq,
		providerName: route.Provider,
		model:        responseReq.Model,
		prov:         prov,
		rp:           rp,
	}, nil
}

func (s *Service) emitResponseProviderRequestStarted(ctx context.Context, req normalized.ResponseRequest, resolved *resolvedResponse) {
	s.audit.Record(ctx, audit.Event{
		EventType:  audit.EventProviderRequestStarted,
		RequestID:  req.RequestId,
		TenantID:   req.TenantID,
		RouteID:    req.RouteID,
		Provider:   resolved.providerName,
		Model:      resolved.model,
		OccurredAt: time.Now(),
	})
}

func mapResponseResult(requestID string, resp *provider.ResponseResult) *normalized.ResponseResponse {
	if resp == nil {
		return &normalized.ResponseResponse{RequestId: requestID}
	}

	output := make([]normalized.ResponseItem, 0, len(resp.Output))
	for _, item := range resp.Output {
		out := normalized.ResponseItem{
			Type:      item.Type,
			Role:      item.Role,
			CallID:    item.CallID,
			Name:      item.Name,
			Arguments: item.Arguments,
		}
		if len(item.Content) > 0 {
			out.Content = make([]normalized.ResponseContentPart, 0, len(item.Content))
			for _, part := range item.Content {
				out.Content = append(out.Content, normalized.ResponseContentPart{
					Type: part.Type,
					Text: part.Text,
				})
			}
		}
		output = append(output, out)
	}

	return &normalized.ResponseResponse{
		RequestId:    requestID,
		ID:           resp.ID,
		Status:       resp.Status,
		Model:        resp.Model,
		Output:       output,
		InputTokens:  resp.Usage.InputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		UsagePresent: resp.UsagePresent,
		CreatedAt:    resp.CreatedAt,
	}
}

const parallelToolsMarker = "parallel-tools-request"

type Service struct {
	registry *provider.Registry
	resolved config.ResolvedConfig
	audit    audit.Logger
}

func New(registry *provider.Registry, resolved config.ResolvedConfig, auditLogger audit.Logger) *Service {
	if auditLogger == nil {
		auditLogger = audit.NopLogger{}
	}
	return &Service{registry: registry, resolved: resolved, audit: auditLogger}
}

type resolvedCompletion struct {
	completionReq *provider.CompletionRequest
	providerName  string
	model         string
	prov          provider.Provider
}

func (s *Service) Complete(ctx context.Context, req normalized.ChatRequest) (*normalized.ChatResponse, error) {
	resolved, err := s.resolveCompletion(req)
	if err != nil {
		return nil, err
	}

	s.emitProviderRequestStarted(ctx, req, resolved)

	resp, err := resolved.prov.Complete(ctx, *resolved.completionReq)
	if err != nil {
		return nil, err
	}

	return &normalized.ChatResponse{
		RequestId:    req.RequestId,
		Content:      resp.Content,
		Model:        resp.Model,
		ToolCalls:    mapToolCalls(resp.ToolCalls),
		FinishReason: resp.StopReason,
		InputTokens:  resp.Usage.InputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		UsagePresent: resp.UsagePresent,
	}, nil
}

func (s *Service) CompleteStream(ctx context.Context, req normalized.ChatRequest) (*provider.StreamResponse, error) {
	if len(req.Tools) > 0 {
		return nil, &validator.ValidationError{
			Field:  "stream",
			Reason: "streaming is not supported for tool requests",
		}
	}

	resolved, err := s.resolveCompletion(req)
	if err != nil {
		return nil, err
	}

	s.emitProviderRequestStarted(ctx, req, resolved)

	streamResp, err := resolved.prov.Stream(ctx, *resolved.completionReq)
	if err != nil {
		return nil, err
	}
	if streamResp == nil {
		return nil, fmt.Errorf("provider %q returned nil stream response", resolved.providerName)
	}

	streamResp.Provider = resolved.providerName
	streamResp.Model = resolved.model
	return streamResp, nil
}

func (s *Service) resolveCompletion(req normalized.ChatRequest) (*resolvedCompletion, error) {
	tenant, ok := s.resolved.Tenants[req.TenantID]
	if !ok {
		return nil, fmt.Errorf("tenant %q not found in resolved config", req.TenantID)
	}
	route, ok := tenant.Routes[req.RouteID]
	if !ok {
		return nil, fmt.Errorf("route %q not found for tenant %q", req.RouteID, req.TenantID)
	}

	completionReq, err := validator.ValidateAndMerge(req, route)
	if err != nil {
		return nil, err
	}

	creds, ok := tenant.ProviderKeys[route.Provider]
	if !ok {
		return nil, fmt.Errorf("no credentials configured for provider %q (tenant %q)", route.Provider, req.TenantID)
	}
	completionReq.APIKey = creds.APIKey
	completionReq.BaseURL = creds.BaseURL
	completionReq.APIVersion = creds.APIVersion

	prov, ok := s.registry.Get(route.Provider)
	if !ok {
		return nil, fmt.Errorf("provider %q is not registered", route.Provider)
	}

	return &resolvedCompletion{
		completionReq: completionReq,
		providerName:  route.Provider,
		model:         completionReq.Model,
		prov:          prov,
	}, nil
}

func (s *Service) emitProviderRequestStarted(ctx context.Context, req normalized.ChatRequest, resolved *resolvedCompletion) {
	s.audit.Record(ctx, audit.Event{
		EventType:  audit.EventProviderRequestStarted,
		RequestID:  req.RequestId,
		TenantID:   req.TenantID,
		RouteID:    req.RouteID,
		Provider:   resolved.providerName,
		Model:      resolved.model,
		OccurredAt: time.Now(),
	})
}

func mapToolCalls(calls []provider.ToolCall) []normalized.ToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]normalized.ToolCall, len(calls))
	for i, tc := range calls {
		out[i] = normalized.ToolCall{
			ID:   tc.ID,
			Type: tc.Type,
			Function: normalized.FunctionCall{
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			},
		}
	}
	return out
}
