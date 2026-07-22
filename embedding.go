package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

const embeddingEndpoint = "https://generativelanguage.googleapis.com/v1beta/models/gemini-embedding-001:embedContent"

type embeddingClient struct {
	apiKey string
}

type embedRequest struct {
	Content struct {
		Parts []geminiPart `json:"parts"`
	} `json:"content"`
	EmbedContentConfig struct {
		TaskType string `json:"taskType"`
	} `json:"embedContentConfig"`
}

type embedResponse struct {
	Embedding struct {
		Values []float64 `json:"values"`
	} `json:"embedding"`
}

// lastUserMessage picks the text to embed for a semantic-cache lookup —
// unused while semantic caching is disabled (see main.go), kept alongside the
// rest of that parked code.
func lastUserMessage(messages []ChatMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].Content
		}
	}
	return ""
}

// Embed returns a vector representing text's meaning, using Gemini's
// SEMANTIC_SIMILARITY task type — the mode Google recommends specifically for
// comparing two texts for similarity, as opposed to retrieval-style embedding.
func (c *embeddingClient) Embed(text string) ([]float64, error) {
	var req embedRequest
	req.Content.Parts = []geminiPart{{Text: text}}
	req.EmbedContentConfig.TaskType = "SEMANTIC_SIMILARITY"

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequest(http.MethodPost, embeddingEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("x-goog-api-key", c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, &providerError{statusCode: resp.StatusCode, body: string(respBody)}
	}

	var embedResp embedResponse
	if err := json.Unmarshal(respBody, &embedResp); err != nil {
		return nil, err
	}
	return embedResp.Embedding.Values, nil
}
