package normalized

import "encoding/json"

// ResponseRequest is the protocol-agnostic envelope for Responses API execution.
type ResponseRequest struct {
	RequestId string
	TenantID  string
	RouteID   string
	Model     string
	Stream    bool

	Instructions       string
	Input              json.RawMessage
	Tools              []Tool
	ToolChoice         []byte
	Store              *bool
	PreviousResponseID string

	MaxOutputTokens  *int
	Temperature      *float64
	TopP             *float64
	TopK             *int
	PresencePenalty  *float64
	FrequencyPenalty *float64
	Stop             []string
	ReasoningEffort  string
}

// ResponseItem is a typed element in Responses input or output arrays.
type ResponseItem struct {
	Type      string
	Role      string
	Content   []ResponseContentPart
	CallID    string
	Name      string
	Arguments string
	Output    string
}

// ResponseContentPart is a text block in a Responses message item.
type ResponseContentPart struct {
	Type string
	Text string
}

// ResponseResponse is the internal Responses execution result.
type ResponseResponse struct {
	RequestId    string
	ID           string
	Status       string
	Model        string
	Output       []ResponseItem
	InputTokens  int
	OutputTokens int
	UsagePresent bool
	CreatedAt    int64
}
