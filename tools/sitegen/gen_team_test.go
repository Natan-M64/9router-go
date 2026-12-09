package main

import "testing"

// A contributor the REST API types as "Bot" and one it does not but that is
// still automation (ImgBot commits through a GitHub App user account) must both
// land in the "Not listed" section; a person must not.
func TestIsAutomation(t *testing.T) {
	tests := []struct {
		name string
		c    contributor
		want bool
	}{
		{"typed bot", contributor{Login: "dependabot[bot]", Type: "Bot"}, true},
		{"imgbot app user", contributor{Login: "ImgBotApp", Type: "User"}, true},
		{"imgbot case variant", contributor{Login: "imgbotapp", Type: "User"}, true},
		{"person", contributor{Login: "octocat", Type: "User"}, false},
		{"empty", contributor{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isAutomation(tt.c); got != tt.want {
				t.Errorf("isAutomation(%+v) = %v, want %v", tt.c, got, tt.want)
			}
		})
	}
}
