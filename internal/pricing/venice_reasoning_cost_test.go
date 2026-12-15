package pricing

import (
	"math"
	"testing"
)

func TestEstimateCostVeniceReasoningBoundaries(t *testing.T) {
	const model = "test-reasoning"
	SetUserPricingOverrides(UserPricingOverrides{
		"venice": {model: {OutputPer1M: 2, ReasoningPer1M: 5}},
		"other":  {model: {OutputPer1M: 2, ReasoningPer1M: 5}},
	})
	t.Cleanup(func() { SetUserPricingOverrides(nil) })
	for _, tt := range []struct {
		name, provider        string
		completion, reasoning int
		want                  float64
	}{
		{"no reasoning", "venice", 10, 0, 20e-6},
		{"all reasoning", "VENICE", 10, 10, 50e-6},
		{"invalid excess capped", "venice", 10, 20, 50e-6},
		{"negative completion with reasoning", "venice", -10, 3, 0},
		{"negative completion without reasoning", "venice", -10, 0, 0},
		{"other provider unchanged", "other", 10, 5, 45e-6},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := EstimateCost(tt.provider, model, TokenCounts{CompletionTokens: tt.completion, ReasoningTokens: tt.reasoning})
			if math.Abs(got-tt.want) > 1e-12 {
				t.Errorf("cost = %g, want %g", got, tt.want)
			}
		})
	}
}
