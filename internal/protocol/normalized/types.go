package normalized

// ChatRequest is the protocol-agnostic internal envelope that the gateway core
// works with. All transports (HTTP today, gRPC/WebSocket later) map into this
// type before calling gateway.Service.Complete.
type ChatRequest struct {
	RequestId         string
	TenantID          string
	RouteID           string
	Model             string
	Messages          []Message
	Stream            bool
	Tools             []Tool
	ToolChoice        []byte
	ParallelToolCalls *bool

	MaxTokens        *int
	Temperature      *float64
	TopP             *float64
	TopK             *int
	PresencePenalty  *float64
	FrequencyPenalty *float64
	Stop             []string
	ReasoningEffort  string
}

type Message struct {
	Role       string
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
	Name       string
}

type Tool struct {
	Type     string
	Function Function
}

type Function struct {
	Name        string
	Description string
	Parameters  []byte
}

type ToolCall struct {
	ID       string
	Type     string
	Function FunctionCall
}

type FunctionCall struct {
	Name      string
	Arguments string
}

// ChatResponse is the internal response envelope returned by gateway.Service.
type ChatResponse struct {
	RequestId    string
	Content      string
	Model        string
	ToolCalls    []ToolCall
	FinishReason string
	InputTokens  int
	OutputTokens int
	UsagePresent bool
}
