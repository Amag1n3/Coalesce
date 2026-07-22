package main

// modelPricing is USD cost per token, snapshotted 2026-07 — providers change
// prices and rename/deprecate models over time, so this is a point-in-time
// table, not a live lookup. Verified against Groq's own /v1/models response
// and Gemini's published pricing at the time this was written.
type modelPricing struct {
	promptPerToken     float64
	completionPerToken float64
}

var pricingTable = map[string]modelPricing{
	"llama-3.1-8b-instant":    {promptPerToken: 0.00000005, completionPerToken: 0.00000008},
	"llama-3.3-70b-versatile": {promptPerToken: 0.00000059, completionPerToken: 0.00000079},
	"gemini-2.5-flash":        {promptPerToken: 0.0000003, completionPerToken: 0.0000025},
}

// estimateCost returns 0 for a model with no known pricing — silently
// under-reporting cost is worse than a visible zero for an unpriced model.
func estimateCost(model string, usage ChatUsage) float64 {
	p, ok := pricingTable[model]
	if !ok {
		return 0
	}
	return float64(usage.PromptTokens)*p.promptPerToken + float64(usage.CompletionTokens)*p.completionPerToken
}
