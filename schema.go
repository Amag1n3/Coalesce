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
}

type ChatChoice struct {
	Message ChatMessage `json:"message"`
}

type ChatResponse struct {
	ID      string       `json:"id"`
	Choices []ChatChoice `json:"choices"`
}

// Provider is implemented by every upstream LLM adapter (Groq, Gemini, ...).
type Provider interface {
	ChatCompletion(req ChatRequest) (*ChatResponse, error)
}
