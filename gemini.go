package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const geminiEndpoint = "https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent"
const geminiStreamEndpoint = "https://generativelanguage.googleapis.com/v1beta/models/%s:streamGenerateContent?alt=sse"

type geminiClient struct {
	apiKey string
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	Contents []geminiContent `json:"contents"`
}

type geminiResponse struct {
	Candidates []struct {
		Content geminiContent `json:"content"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		// ThoughtsTokenCount: Gemini 2.5+ "thinking" tokens — generated and billed
		// at the output rate, but NOT included in CandidatesTokenCount. Folded into
		// our own CompletionTokens below so PromptTokens+CompletionTokens==TotalTokens
		// holds for every provider, and cost isn't silently undercounted.
		ThoughtsTokenCount int `json:"thoughtsTokenCount"`
		TotalTokenCount    int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
}

// toGeminiContents translates the unified messages shape into Gemini's contents/parts
// shape, including the "assistant" -> "model" role rename Gemini requires.
func toGeminiContents(messages []ChatMessage) []geminiContent {
	contents := make([]geminiContent, 0, len(messages))
	for _, m := range messages {
		role := m.Role
		if role == "assistant" {
			role = "model"
		}
		contents = append(contents, geminiContent{Role: role, Parts: []geminiPart{{Text: m.Content}}})
	}
	return contents
}

func (c *geminiClient) ChatCompletion(req ChatRequest) (*ChatResponse, error) {
	body, err := json.Marshal(geminiRequest{Contents: toGeminiContents(req.Messages)})
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf(geminiEndpoint, req.Model)
	httpReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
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

	var gResp geminiResponse
	if err := json.Unmarshal(respBody, &gResp); err != nil {
		return nil, err
	}
	if len(gResp.Candidates) == 0 || len(gResp.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("gemini: empty response")
	}

	return &ChatResponse{
		ID:    req.Model,
		Model: req.Model,
		Choices: []ChatChoice{
			{Message: ChatMessage{Role: "assistant", Content: gResp.Candidates[0].Content.Parts[0].Text}},
		},
		Usage: ChatUsage{
			PromptTokens:     gResp.UsageMetadata.PromptTokenCount,
			CompletionTokens: gResp.UsageMetadata.CandidatesTokenCount + gResp.UsageMetadata.ThoughtsTokenCount,
			TotalTokens:      gResp.UsageMetadata.TotalTokenCount,
		},
	}, nil
}

// StreamChatCompletion reads Gemini's SSE stream (?alt=sse) and emits plain text deltas.
// Gemini doesn't send an explicit end-of-stream marker — the connection just closes.
func (c *geminiClient) StreamChatCompletion(req ChatRequest, onChunk func(content string)) error {
	body, err := json.Marshal(geminiRequest{Contents: toGeminiContents(req.Messages)})
	if err != nil {
		return err
	}

	url := fmt.Sprintf(geminiStreamEndpoint, req.Model)
	httpReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("x-goog-api-key", c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return &providerError{statusCode: resp.StatusCode, body: string(respBody)}
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}

		var chunk geminiResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Candidates) > 0 && len(chunk.Candidates[0].Content.Parts) > 0 {
			onChunk(chunk.Candidates[0].Content.Parts[0].Text)
		}
	}
	return scanner.Err()
}
