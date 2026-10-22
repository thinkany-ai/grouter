package model

import "testing"

func TestNormalizeGroupModelNames(t *testing.T) {
	got := normalizeGroupModelNames([]string{" gpt-4.1 ", "", "gpt-4.1", "imagen"})
	want := []string{"gpt-4.1", "imagen"}
	if len(got) != len(want) {
		t.Fatalf("normalized names = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("normalized names = %#v, want %#v", got, want)
		}
	}
}

func TestUserAccessPolicyAllowsModel(t *testing.T) {
	unrestricted := &UserAccessPolicy{}
	if !unrestricted.AllowsModel("anything") {
		t.Fatal("ungrouped policy should allow every model")
	}

	restricted := &UserAccessPolicy{Restricted: true, AllowedModels: map[string]bool{"allowed": true}}
	if !restricted.AllowsModel("allowed") {
		t.Fatal("restricted policy should allow an allow-listed model")
	}
	if restricted.AllowsModel("blocked") {
		t.Fatal("restricted policy should reject a model outside the allow-list")
	}

	empty := &UserAccessPolicy{Restricted: true, AllowedModels: map[string]bool{}}
	if empty.AllowsModel("anything") {
		t.Fatal("an empty grouped allow-list should reject every model")
	}
}

func TestApplyUserGroupMarkup(t *testing.T) {
	tests := []struct {
		name   string
		amount int64
		bps    int
		want   int64
	}{
		{name: "default", amount: 1_000_000, bps: 0, want: 1_000_000},
		{name: "markup", amount: 1_000_000, bps: 15_000, want: 1_500_000},
		{name: "discount", amount: 1_000_000, bps: 8_000, want: 800_000},
		{name: "round nearest", amount: 3, bps: 15_000, want: 5},
		{name: "zero amount", amount: 0, bps: 20_000, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ApplyUserGroupMarkup(tt.amount, tt.bps); got != tt.want {
				t.Fatalf("ApplyUserGroupMarkup(%d, %d) = %d, want %d", tt.amount, tt.bps, got, tt.want)
			}
		})
	}
}

func TestAllowListPermitsQualifiedNames(t *testing.T) {
	allowed := map[string]bool{"together/deepseek-v4": true, "legacy-model": true}
	cases := map[string]bool{
		"together/deepseek-v4":   true,
		"openrouter/deepseek-v4": false,
		"deepseek-v4":            false,
		// lists saved before qualified ids keep covering their bare names
		"legacy-model":          true,
		"together/legacy-model": true,
	}
	for name, want := range cases {
		if got := AllowListPermits(allowed, name); got != want {
			t.Errorf("AllowListPermits(%q) = %v, want %v", name, got, want)
		}
	}
}
