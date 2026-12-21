package relay

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func balanceServer(t *testing.T, routes map[string]string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" && r.Header.Get("xi-api-key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		for prefix, body := range routes {
			if strings.HasPrefix(r.URL.Path, prefix) {
				w.Write([]byte(body))
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestFetchBalance(t *testing.T) {
	cases := []struct {
		name        string
		provider    func(base string) model.Provider
		routes      map[string]string
		value       float64
		unit        string
		unsupported bool
	}{
		{
			name: "deepseek prefers USD",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeDeepSeek, Key: "k", BaseURL: base}
			},
			routes: map[string]string{"/user/balance": `{"is_available":true,"balance_infos":[
				{"currency":"CNY","total_balance":"567.31"},{"currency":"USD","total_balance":"12.50"}]}`},
			value: 12.5, unit: "USD",
		},
		{
			name: "kie credits",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeKie, Key: "k", BaseURL: base}
			},
			routes: map[string]string{"/api/v1/chat/credit": `{"code":200,"msg":"success","data":9768.0}`},
			value:  9768, unit: "credits",
		},
		{
			name: "elevenlabs characters",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeElevenLabs, Key: "k", BaseURL: base}
			},
			routes: map[string]string{"/v1/user/subscription": `{"character_count":2500,"character_limit":10000}`},
			value:  7500, unit: "characters",
		},
		{
			name: "yir wallet balance",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeYir, Key: "k", BaseURL: base}
			},
			routes: map[string]string{"/v1/balance": `{"object":"balance","currency":"USD","available_amount":"42.75","held_amount":"0.00","total_amount":"42.75"}`},
			value:  42.75, unit: "USD",
		},
		{
			name: "tokenrouter credits balance",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeTokenRouter, Key: "k", BaseURL: base}
			},
			routes: map[string]string{"/v1/credits": `{"data":{"total_credits":100.0,"total_usage":18.25}}`},
			value:  81.75, unit: "USD",
		},
		{
			name: "new-api gateway: total quota minus usage in cents",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeCustom, Key: "k", BaseURL: base + "/v1"}
			},
			routes: map[string]string{
				"/v1/dashboard/billing/subscription": `{"object":"billing_subscription","hard_limit_usd":10.5}`,
				"/v1/dashboard/billing/usage":        `{"object":"list","total_usage":250}`,
			},
			value: 8, unit: "USD",
		},
		{
			name: "new-api unlimited token",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeCustom, Key: "k", BaseURL: base + "/v1"}
			},
			routes: map[string]string{
				"/v1/dashboard/billing/subscription": `{"object":"billing_subscription","hard_limit_usd":100000000}`,
			},
			unsupported: true,
		},
		{
			name: "a web page is not a balance",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeAnthropic, Key: "k", BaseURL: base}
			},
			routes:      map[string]string{"/dashboard": `<!doctype html><html></html>`},
			unsupported: true,
		},
		{
			name: "no balance API",
			provider: func(base string) model.Provider {
				return model.Provider{Type: model.ProviderTypeReplicate, Key: "k", BaseURL: base}
			},
			unsupported: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.provider(balanceServer(t, tc.routes))
			balance, err := FetchBalance(&p)
			var unsupported *ErrBalanceUnsupported
			if tc.unsupported {
				if !errors.As(err, &unsupported) {
					t.Fatalf("want unsupported, got %v / %+v", err, balance)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if balance.Value != tc.value || balance.Unit != tc.unit {
				t.Fatalf("got %v %s, want %v %s", balance.Value, balance.Unit, tc.value, tc.unit)
			}
		})
	}
}

func TestOfficialHostsHaveNoBalance(t *testing.T) {
	p := model.Provider{Type: model.ProviderTypeOpenAI, Key: "k", BaseURL: "https://api.openai.com/v1"}
	var unsupported *ErrBalanceUnsupported
	if _, err := FetchBalance(&p); !errors.As(err, &unsupported) {
		t.Fatalf("want unsupported for the official API, got %v", err)
	}
}
