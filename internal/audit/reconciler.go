package audit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type Flusher interface {
	Flush()
}

type StreamCopyResult struct {
	InputTokens   int
	OutputTokens  int
	UsageSource   string
	Completed     bool
	AbortReason   string
	StartedWriting bool
	CopyErr       error
}

type StreamCopyConfig struct {
	Provider  string
	BaseEvent Event
	Logger    Logger
}

// CopyStream forwards SSE bytes to dst while observing usage events.
func CopyStream(ctx context.Context, dst io.Writer, src io.ReadCloser, flusher Flusher, cfg StreamCopyConfig) StreamCopyResult {
	defer src.Close()

	result := StreamCopyResult{UsageSource: UsageSourceEstimated}
	usage := usageObserver{provider: cfg.Provider}

	reader := bufio.NewReader(src)
	var frame bytes.Buffer

	for {
		if err := ctx.Err(); err != nil {
			result.CopyErr = err
			if result.StartedWriting {
				result.AbortReason = AbortReasonClientDisconnect
			} else {
				result.AbortReason = AbortReasonContextCanceled
			}
			break
		}

		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			frame.WriteString(line)
			usage.observeLine(strings.TrimRight(line, "\r\n"))

			if _, writeErr := dst.Write([]byte(line)); writeErr != nil {
				result.CopyErr = writeErr
				result.StartedWriting = true
				if ctx.Err() != nil {
					result.AbortReason = AbortReasonClientDisconnect
				} else {
					result.AbortReason = AbortReasonProviderError
				}
				break
			}
			result.StartedWriting = true
		}

		if line == "\n" || line == "\r\n" {
			if frame.Len() > 0 {
				if flusher != nil {
					flusher.Flush()
				}
				frame.Reset()
			}
		}

		if err == io.EOF {
			if frame.Len() > 0 && flusher != nil {
				flusher.Flush()
			}
			result.Completed = true
			break
		}
		if err != nil {
			result.CopyErr = err
			if ctx.Err() != nil && result.StartedWriting {
				result.AbortReason = AbortReasonClientDisconnect
			} else if ctx.Err() != nil {
				result.AbortReason = AbortReasonContextCanceled
			} else {
				result.AbortReason = AbortReasonProviderError
			}
			break
		}
	}

	if usage.found {
		result.InputTokens = usage.inputTokens
		result.OutputTokens = usage.outputTokens
		result.UsageSource = UsageSourceProviderReported
	}

	if cfg.Logger != nil {
		usageEvent := cfg.BaseEvent
		usageEvent.EventType = EventUsageReconciled
		usageEvent.OccurredAt = time.Now()
		usageEvent.InputTokens = result.InputTokens
		usageEvent.OutputTokens = result.OutputTokens
		usageEvent.UsageSource = result.UsageSource
		cfg.Logger.Record(ctx, usageEvent)
	}

	return result
}

type usageObserver struct {
	provider     string
	found        bool
	inputTokens  int
	outputTokens int
}

func (o *usageObserver) observeLine(line string) {
	if !strings.HasPrefix(line, "data:") {
		return
	}
	payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if payload == "" || payload == "[DONE]" {
		return
	}

	switch o.provider {
	case "anthropic":
		o.observeAnthropic(payload)
	default:
		o.observeOpenAI(payload)
	}
}

func (o *usageObserver) observeOpenAI(payload string) {
	var chunk struct {
		Usage *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(payload), &chunk); err != nil || chunk.Usage == nil {
		return
	}
	o.found = true
	o.inputTokens = chunk.Usage.PromptTokens
	o.outputTokens = chunk.Usage.CompletionTokens
}

func (o *usageObserver) observeAnthropic(payload string) {
	var event struct {
		Type  string `json:"type"`
		Usage *struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(payload), &event); err != nil || event.Usage == nil {
		return
	}
	if event.Type != "message_delta" && event.Type != "message_start" {
		return
	}
	o.found = true
	if event.Usage.InputTokens > 0 {
		o.inputTokens = event.Usage.InputTokens
	}
	if event.Usage.OutputTokens > 0 {
		o.outputTokens = event.Usage.OutputTokens
	}
}

// ClearWriteDeadline attempts to disable the server write deadline for SSE.
func ClearWriteDeadline(w http.ResponseWriter) error {
	rc := http.NewResponseController(w)
	return rc.SetWriteDeadline(time.Time{})
}
