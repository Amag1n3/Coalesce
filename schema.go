package main

// ChatMessage, ChatRequest, and ChatResponse are the gateway's external API shape —
// deliberately OpenAI/Groq-compatible, since that's already the de facto standard
// most clients expect. Every provider adapter translates to/from this shape.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`
	Stream   bool          `json:"stream,omitempty"`
	// FallbackModels is the caller's opt-in fallback order: if Model's provider
	// circuit is open (or the request ultimately fails), try these in order.
	// The gateway never substitutes a model the caller didn't ask for.
	FallbackModels []string `json:"fallback_models,omitempty"`
}

type ChatChoice struct {
	Message ChatMessage `json:"message"`
}

type ChatUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type ChatResponse struct {
	ID      string       `json:"id"`
	Model   string       `json:"model"`
	Choices []ChatChoice `json:"choices"`
	Usage   ChatUsage    `json:"usage"`
}

// ChatStreamChunk mirrors OpenAI/Groq's streaming delta shape — the gateway's
// unified format for one incremental piece of a response, regardless of provider.
type ChatDelta struct {
	Content string `json:"content"`
}

type ChatStreamChoice struct {
	Delta ChatDelta `json:"delta"`
}

type ChatStreamChunk struct {
	ID      string             `json:"id"`
	Model   string             `json:"model"`
	Choices []ChatStreamChoice `json:"choices"`
}

// Provider is implemented by every upstream LLM adapter (Groq, Gemini, ...).
type Provider interface {
	ChatCompletion(req ChatRequest) (*ChatResponse, error)
	// StreamChatCompletion calls onChunk once per incremental piece of text,
	// already normalized to plain text regardless of the provider's own wire format.
	StreamChatCompletion(req ChatRequest, onChunk func(content string)) error
}
