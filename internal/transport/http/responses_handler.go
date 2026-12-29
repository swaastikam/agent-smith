package httptransport

import (
	"net/http"
	"time"

	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/logger"
	"github.com/agent-smith/internal/protocol/normalized"
	"github.com/agent-smith/internal/protocol/openai"
	"github.com/agent-smith/internal/routectx"
	"github.com/agent-smith/internal/tenantctx"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func (h *Handler) Responses(c *gin.Context) {
	var req openai.CreateResponseRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		writeBadRequest(c, "invalid request body")
		return
	}

	if err := openai.ValidateResponsesRequest(req); err != nil {
		writeBadRequest(c, err.Error())
		return
	}

	requestId := getRequestId(c)
	tenantID, _ := tenantctx.GetTenantID(c)
	routeID, _ := routectx.GetRouteID(c)

	normalizedReq, err := openai.ResponsesToResponseRequest(req, openai.RequestMeta{
		RequestId: requestId,
		TenantID:  tenantID,
		RouteID:   routeID,
	})
	if err != nil {
		writeBadRequest(c, err.Error())
		return
	}

	h.audit.Record(c.Request.Context(), audit.Event{
		EventType:  audit.EventRequestStarted,
		RequestID:  requestId,
		TenantID:   tenantID,
		RouteID:    routeID,
		Model:      req.Model,
		OccurredAt: time.Now(),
	})

	if req.Stream {
		h.handleStreamingResponses(c, normalizedReq, req.Model)
		return
	}

	start := time.Now()
	resp, err := h.gateway.Respond(c.Request.Context(), normalizedReq)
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

	h.emitResponsesUsage(c, requestId, tenantID, routeID, req.Model, resp)

	responseModel := req.Model
	if resp.Model != "" {
		responseModel = resp.Model
	}

	out := openai.FromResponseResponse(*resp, requestId, responseModel)
	if out.CreatedAt == 0 {
		out.CreatedAt = time.Now().Unix()
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) GetResponse(c *gin.Context) {
	responseID := c.Param("id")
	if responseID == "" {
		writeBadRequest(c, "response id is required")
		return
	}

	requestId := getRequestId(c)
	tenantID, _ := tenantctx.GetTenantID(c)
	routeID, _ := routectx.GetRouteID(c)

	resp, err := h.gateway.GetResponse(c.Request.Context(), tenantID, routeID, requestId, responseID)
	if err != nil {
		writeGatewayError(c, err)
		return
	}

	c.JSON(http.StatusOK, openai.FromResponseResponse(*resp, requestId, resp.Model))
}

func (h *Handler) DeleteResponse(c *gin.Context) {
	responseID := c.Param("id")
	if responseID == "" {
		writeBadRequest(c, "response id is required")
		return
	}

	requestId := getRequestId(c)
	tenantID, _ := tenantctx.GetTenantID(c)
	routeID, _ := routectx.GetRouteID(c)

	if err := h.gateway.DeleteResponse(c.Request.Context(), tenantID, routeID, requestId, responseID); err != nil {
		writeGatewayError(c, err)
		return
	}

	c.JSON(http.StatusOK, openai.DeleteResponseResult{
		Id:      responseID,
		Object:  "response",
		Deleted: true,
	})
}

func (h *Handler) handleStreamingResponses(c *gin.Context, normalizedReq normalized.ResponseRequest, requestModel string) {
	requestId := normalizedReq.RequestId
	tenantID := normalizedReq.TenantID
	routeID := normalizedReq.RouteID
	start := time.Now()

	streamResp, err := h.gateway.RespondStream(c.Request.Context(), normalizedReq)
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

func (h *Handler) emitResponsesUsage(c *gin.Context, requestID, tenantID, routeID, model string, resp *normalized.ResponseResponse) {
	usageSource := audit.UsageSourceEstimated
	inputTokens := 0
	outputTokens := 0
	if resp != nil && resp.UsagePresent {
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
