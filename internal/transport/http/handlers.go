package httptransport

import (
	"errors"
	"net/http"
	"time"

	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/gateway"
	"github.com/agent-smith/internal/logger"
	"github.com/agent-smith/internal/protocol/normalized"
	"github.com/agent-smith/internal/protocol/openai"
	"github.com/agent-smith/internal/provider"
	"github.com/agent-smith/internal/routectx"
	"github.com/agent-smith/internal/tenantctx"
	"github.com/agent-smith/internal/validator"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type Handler struct {
	gateway *gateway.Service
	audit   audit.Logger
}

func NewHandler(gateway *gateway.Service, auditLogger audit.Logger) *Handler {
	if auditLogger == nil {
		auditLogger = audit.NopLogger{}
	}
	return &Handler{
		gateway: gateway,
		audit:   auditLogger,
	}
}

func (h *Handler) ChatCompletions(c *gin.Context) {
	var req openai.ChatCompletionRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		writeBadRequest(c, "invalid request body")
		return
	}

	if err := openai.ValidateRequest(req); err != nil {
		writeBadRequest(c, err.Error())
		return
	}

	if req.Stream && len(req.Tools) > 0 {
		c.JSON(http.StatusBadRequest, openai.ErrorResponse{
			Error: openai.ErrorBody{
				Message: "streaming is not supported for tool requests",
				Type:    "invalid_request_error",
			},
		})
		return
	}

	requestId := getRequestId(c)
	tenantID, _ := tenantctx.GetTenantID(c)
	routeID, _ := routectx.GetRouteID(c)

	normalizedReq := openai.ToNormalized(req, openai.RequestMeta{
		RequestId: requestId,
		TenantID:  tenantID,
		RouteID:   routeID,
	})

	h.audit.Record(c.Request.Context(), audit.Event{
		EventType:  audit.EventRequestStarted,
		RequestID:  requestId,
		TenantID:   tenantID,
		RouteID:    routeID,
		Model:      req.Model,
		OccurredAt: time.Now(),
	})

	if req.Stream {
		h.handleStreamingChat(c, normalizedReq, req.Model)
		return
	}

	start := time.Now()
	resp, err := h.gateway.Complete(c.Request.Context(), normalizedReq)
	if err != nil {
		writeGatewayError(c, err)
		return
	}

	h.audit.Record(c.Request.Context(), audit.Event{
		EventType:  audit.EventRequestCompleted,
		RequestID:  requestId,
		TenantID:   tenantID,
		RouteID:    routeID,
		Model:      req.Model,
		OccurredAt: time.Now(),
		DurationMs: time.Since(start).Milliseconds(),
	})

	h.emitNonStreamingUsage(c, requestId, tenantID, routeID, req.Model, resp)

	responseModel := req.Model
	if resp.Model != "" {
		responseModel = resp.Model
	}

	c.JSON(http.StatusOK, openai.FromNormalized(*resp, requestId, responseModel))
}

func (h *Handler) handleStreamingChat(c *gin.Context, normalizedReq normalized.ChatRequest, requestModel string) {
	requestId := normalizedReq.RequestId
	tenantID := normalizedReq.TenantID
	routeID := normalizedReq.RouteID
	start := time.Now()

	streamResp, err := h.gateway.CompleteStream(c.Request.Context(), normalizedReq)
	if err != nil {
		writeGatewayError(c, err)
		return
	}

	if err := audit.ClearWriteDeadline(c.Writer); err != nil {
		logger.L().Warn("failed to clear write deadline for streaming response",
			zap.String("request_id", requestId),
			zap.Error(err),
		)
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	var flusher audit.Flusher
	if f, ok := c.Writer.(audit.Flusher); ok {
		flusher = f
	}

	copyResult := audit.CopyStream(c.Request.Context(), c.Writer, streamResp.Body, flusher, audit.StreamCopyConfig{
		Provider: streamResp.Provider,
		Logger:   h.audit,
		BaseEvent: audit.Event{
			RequestID: requestId,
			TenantID:  tenantID,
			RouteID:   routeID,
			Provider:  streamResp.Provider,
			Model:     firstNonEmpty(streamResp.Model, requestModel),
		},
	})

	durationMs := time.Since(start).Milliseconds()
	if copyResult.Completed && copyResult.CopyErr == nil {
		h.audit.Record(c.Request.Context(), audit.Event{
			EventType:  audit.EventStreamCompleted,
			RequestID:  requestId,
			TenantID:   tenantID,
			RouteID:    routeID,
			Model:      firstNonEmpty(streamResp.Model, requestModel),
			OccurredAt: time.Now(),
			DurationMs: durationMs,
		})
		return
	}

	abortReason := copyResult.AbortReason
	if abortReason == "" {
		abortReason = audit.AbortReasonProviderError
	}

	h.audit.Record(c.Request.Context(), audit.Event{
		EventType:   audit.EventStreamAborted,
		RequestID:   requestId,
		TenantID:    tenantID,
		RouteID:     routeID,
		Model:       firstNonEmpty(streamResp.Model, requestModel),
		OccurredAt:  time.Now(),
		DurationMs:  durationMs,
		AbortReason: abortReason,
	})
}

func (h *Handler) emitNonStreamingUsage(c *gin.Context, requestID, tenantID, routeID, model string, resp *normalized.ChatResponse) {
	usageSource := audit.UsageSourceEstimated
	inputTokens := 0
	outputTokens := 0
	if resp.UsagePresent {
		usageSource = audit.UsageSourceProviderReported
		inputTokens = resp.InputTokens
		outputTokens = resp.OutputTokens
	}

	h.audit.Record(c.Request.Context(), audit.Event{
		EventType:    audit.EventUsageReconciled,
		RequestID:    requestID,
		TenantID:     tenantID,
		RouteID:      routeID,
		Model:        model,
		OccurredAt:   time.Now(),
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		UsageSource:  usageSource,
	})
}

func writeGatewayError(c *gin.Context, err error) {
	var validationErr *validator.ValidationError
	var providerErr *provider.ProviderError
	var responsesErr *provider.ResponsesNotSupportedError

	switch {
	case errors.As(err, &validationErr):
		c.JSON(http.StatusBadRequest, openai.ErrorResponse{
			Error: openai.ErrorBody{
				Message: validationErr.Error(),
				Type:    "invalid_request_error",
			},
		})
	case errors.As(err, &responsesErr):
		c.JSON(http.StatusNotImplemented, openai.ErrorResponse{
			Error: openai.ErrorBody{
				Message: responsesErr.Error(),
				Type:    "not_supported_error",
			},
		})
	case errors.As(err, &providerErr):
		c.JSON(http.StatusBadGateway, openai.ErrorResponse{
			Error: openai.ErrorBody{
				Message: providerErr.Message,
				Type:    "provider_error",
			},
		})
	default:
		c.JSON(http.StatusInternalServerError, openai.ErrorResponse{
			Error: openai.ErrorBody{
				Message: "gateway execute failed",
				Type:    "internal_error",
			},
		})
	}
}

func writeBadRequest(c *gin.Context, message string) {
	c.JSON(http.StatusBadRequest, openai.ErrorResponse{
		Error: openai.ErrorBody{
			Message: message,
			Type:    "invalid_request_error",
		},
	})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func Health(serviceName string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "ok",
			"service": serviceName,
		})
	}
}

func getRequestId(c *gin.Context) string {
	value, ok := c.Get(RequestIDKey)
	if !ok {
		return ""
	}
	requestId, ok := value.(string)
	if !ok {
		return ""
	}
	return requestId
}
