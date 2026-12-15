package chat

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"9router/proxy/internal/db"
	"9router/proxy/internal/pricing"
	"9router/proxy/internal/translator"
)

// Venice documents reasoning_tokens as a breakdown of completion_tokens:
// https://docs.venice.ai/guides/features/reasoning-models
func TestVeniceReasoningUsageCost(t *testing.T) {
	const model = "deepseek-v4-1-flash-uncensored"
	var response struct {
		Usage translator.OpenAIUsage `json:"usage"`
	}
	if err := json.Unmarshal([]byte(`{"usage":{"prompt_tokens":13,"completion_tokens":501,"total_tokens":514,"completion_tokens_details":{"reasoning_tokens":169}}}`), &response); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		pricing pricing.ModelPricing
		custom  bool
		want    float64
	}{
		{name: "published rate", want: (13*0.33 + 501*1.32) / 1e6},
		{name: "custom reasoning rate", custom: true, pricing: pricing.ModelPricing{InputPer1M: 1, OutputPer1M: 2, ReasoningPer1M: 5}, want: (13.0 + 332*2 + 169*5) / 1e6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pricing.SetUserPricingOverrides(nil)
			t.Cleanup(func() { pricing.SetUserPricingOverrides(nil) })
			if tt.custom {
				pricing.SetUserPricingOverrides(pricing.UserPricingOverrides{"venice": {model: tt.pricing}})
			}
			database, cleanup := setupChatTestDB(t)
			defer cleanup()
			h := NewChatHandler(db.NewRepo(database))
			usage := response.Usage
			h.LogUsage(context.Background(), &UsageLogInfo{Provider: "venice", Model: model, ConnectionID: "venice-reasoning"}, &usage, 120, []byte(`{"messages":[{"role":"user","content":"test"}]}`), nil)
			var tokensJSON string
			var cost float64
			if err := database.QueryRow(`SELECT tokens, cost FROM usageHistory WHERE connectionId = 'venice-reasoning' ORDER BY rowid DESC LIMIT 1`).Scan(&tokensJSON, &cost); err != nil {
				t.Fatal(err)
			}
			if math.Abs(cost-tt.want) > 1e-10 {
				t.Errorf("cost = %.10f, want %.10f", cost, tt.want)
			}
			var tokens map[string]any
			if err := json.Unmarshal([]byte(tokensJSON), &tokens); err != nil {
				t.Fatal(err)
			}
			assertStoredInt(t, tokens, "completion_tokens", 501)
			assertStoredInt(t, tokens, "reasoning_tokens", 169)
		})
	}
}
