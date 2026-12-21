package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

// Balance is an upstream account balance in the unit the provider reports.
type Balance struct {
	Value float64
	Unit  string // "USD", "CNY", "credits" or "characters"
}

// ErrBalanceUnsupported marks providers without a balance API usable with
// the configured key; the message says why.
type ErrBalanceUnsupported struct{ Reason string }

func (e *ErrBalanceUnsupported) Error() string { return e.Reason }

var balanceClient = &http.Client{Timeout: 15 * time.Second}

// new-api / one-api report an unlimited token's quota as this sentinel, which
// says nothing about the account behind it.
const unlimitedQuotaUSD = 100000000

// FetchBalance asks a provider for its remaining account balance. Each fetch
// is a read-only GET and costs nothing.
func FetchBalance(p *model.Provider) (*Balance, error) {
	switch p.Type {
	case model.ProviderTypeOpenRouter:
		return openRouterBalance(p)
	case model.ProviderTypeDeepSeek:
		return deepSeekBalance(p)
	case model.ProviderTypeKie:
		return kieBalance(p)
	case model.ProviderTypeFal:
		return falBalance(p)
	case model.ProviderTypeElevenLabs:
		return elevenLabsBalance(p)
	case model.ProviderTypeYir:
		return yirBalance(p)
	case model.ProviderTypeTokenRouter:
		return tokenRouterBalance(p)
	case model.ProviderTypeCustom, model.ProviderTypeOpenAI, model.ProviderTypeAnthropic:
		if isOfficialHost(p.DefaultBaseURL()) {
			return nil, &ErrBalanceUnsupported{"the official API does not report a balance to API keys"}
		}
		// Gateways and resellers are often new-api / one-api deployments
		return newAPIBalance(p)
	}
	return nil, &ErrBalanceUnsupported{"this provider has no balance API"}
}

func isOfficialHost(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return host == "api.openai.com" || host == "api.anthropic.com" || strings.HasSuffix(host, ".openai.azure.com")
}

// getBalanceJSON performs one GET and decodes a JSON object into out. A
// non-JSON body (e.g. a web page served for an unknown path) counts as
// unsupported rather than as a provider failure.
func getBalanceJSON(rawURL string, header http.Header, out any) (int, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header = header
	req.Header.Set("Accept", "application/json")
	resp, err := balanceClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, newUpstreamError(resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, &ErrBalanceUnsupported{"the provider did not answer the balance request with JSON"}
	}
	return resp.StatusCode, nil
}

func bearer(key string) http.Header {
	return http.Header{"Authorization": {"Bearer " + key}}
}

// openRouterBalance: GET /api/v1/credits → total_credits − total_usage (USD).
func openRouterBalance(p *model.Provider) (*Balance, error) {
	var res struct {
		Data struct {
			TotalCredits float64 `json:"total_credits"`
			TotalUsage   float64 `json:"total_usage"`
		} `json:"data"`
	}
	status, err := getBalanceJSON("https://openrouter.ai/api/v1/credits", bearer(p.Key), &res)
	if status == http.StatusForbidden {
		return nil, &ErrBalanceUnsupported{"OpenRouter requires a management key to read credits"}
	}
	if err != nil {
		return nil, err
	}
	return &Balance{Value: res.Data.TotalCredits - res.Data.TotalUsage, Unit: "USD"}, nil
}

// deepSeekBalance: GET /user/balance → total_balance of the first currency,
// preferring USD when both are reported.
func deepSeekBalance(p *model.Provider) (*Balance, error) {
	var res struct {
		BalanceInfos []struct {
			Currency     string `json:"currency"`
			TotalBalance string `json:"total_balance"`
		} `json:"balance_infos"`
	}
	base := strings.TrimRight(p.DefaultBaseURL(), "/")
	base = strings.TrimSuffix(base, "/v1")
	if _, err := getBalanceJSON(base+"/user/balance", bearer(p.Key), &res); err != nil {
		return nil, err
	}
	if len(res.BalanceInfos) == 0 {
		return nil, errors.New("DeepSeek returned no balance")
	}
	info := res.BalanceInfos[0]
	for _, candidate := range res.BalanceInfos {
		if candidate.Currency == "USD" {
			info = candidate
		}
	}
	value, err := strconv.ParseFloat(info.TotalBalance, 64)
	if err != nil {
		return nil, fmt.Errorf("unreadable DeepSeek balance %q", info.TotalBalance)
	}
	return &Balance{Value: value, Unit: info.Currency}, nil
}

// kieBalance: GET /api/v1/chat/credit → remaining credits.
func kieBalance(p *model.Provider) (*Balance, error) {
	var res struct {
		Code int     `json:"code"`
		Msg  string  `json:"msg"`
		Data float64 `json:"data"`
	}
	base := strings.TrimRight(p.DefaultBaseURL(), "/")
	if _, err := getBalanceJSON(base+"/api/v1/chat/credit", bearer(p.Key), &res); err != nil {
		return nil, err
	}
	if res.Code != http.StatusOK {
		return nil, fmt.Errorf("kie: %s", res.Msg)
	}
	return &Balance{Value: res.Data, Unit: "credits"}, nil
}

// falBalance: GET api.fal.ai/v1/account/billing?expand=credits. fal only
// answers admin-scoped keys.
func falBalance(p *model.Provider) (*Balance, error) {
	var res struct {
		Credits struct {
			CurrentBalance float64 `json:"current_balance"`
			Currency       string  `json:"currency"`
		} `json:"credits"`
	}
	status, err := getBalanceJSON("https://api.fal.ai/v1/account/billing?expand=credits", http.Header{"Authorization": {"Key " + p.Key}}, &res)
	if status == http.StatusForbidden || status == http.StatusUnauthorized {
		return nil, &ErrBalanceUnsupported{"fal reports the balance only to Admin-scoped API keys"}
	}
	if err != nil {
		return nil, err
	}
	unit := strings.ToUpper(res.Credits.Currency)
	if unit == "" {
		unit = "USD"
	}
	return &Balance{Value: res.Credits.CurrentBalance, Unit: unit}, nil
}

// elevenLabsBalance: GET /v1/user/subscription → character_limit −
// character_count. The key needs the user_read permission.
func elevenLabsBalance(p *model.Provider) (*Balance, error) {
	var res struct {
		CharacterCount int64 `json:"character_count"`
		CharacterLimit int64 `json:"character_limit"`
	}
	base := strings.TrimRight(p.DefaultBaseURL(), "/")
	status, err := getBalanceJSON(base+"/v1/user/subscription", http.Header{"xi-api-key": {p.Key}}, &res)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, &ErrBalanceUnsupported{"the ElevenLabs key needs the user_read permission to read its quota"}
	}
	if err != nil {
		return nil, err
	}
	return &Balance{Value: float64(res.CharacterLimit - res.CharacterCount), Unit: "characters"}, nil
}

// yirBalance: GET /v1/balance → available_amount (USD decimal string).
func yirBalance(p *model.Provider) (*Balance, error) {
	var res struct {
		Currency        string `json:"currency"`
		AvailableAmount string `json:"available_amount"`
		TotalAmount     string `json:"total_amount"`
	}
	base := strings.TrimRight(p.DefaultBaseURL(), "/")
	base = strings.TrimSuffix(base, "/v1")
	if _, err := getBalanceJSON(base+"/v1/balance", bearer(p.Key), &res); err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(res.AvailableAmount)
	if raw == "" {
		raw = strings.TrimSpace(res.TotalAmount)
	}
	if raw == "" {
		return nil, errors.New("Yir returned no balance")
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil, fmt.Errorf("unreadable Yir balance %q", raw)
	}
	unit := strings.ToUpper(strings.TrimSpace(res.Currency))
	if unit == "" {
		unit = "USD"
	}
	return &Balance{Value: value, Unit: unit}, nil
}

// tokenRouterBalance: GET /v1/credits → remaining USD credits (supporting both
// OpenRouter-style {"data":{"total_credits":...,"total_usage":...}} and direct
// remaining/balance fields).
func tokenRouterBalance(p *model.Provider) (*Balance, error) {
	type creditFields struct {
		Remaining    *float64 `json:"remaining"`
		Balance      *float64 `json:"balance"`
		TotalCredits *float64 `json:"total_credits"`
		TotalUsage   *float64 `json:"total_usage"`
	}
	var res struct {
		creditFields
		Data *creditFields `json:"data"`
	}
	endpoint := apiEndpointURL(p.DefaultBaseURL(), "/v1/credits")
	if _, err := getBalanceJSON(endpoint, bearer(p.Key), &res); err != nil {
		return nil, err
	}
	extract := func(f *creditFields) (float64, bool) {
		if f == nil {
			return 0, false
		}
		if f.Remaining != nil {
			return *f.Remaining, true
		}
		if f.Balance != nil {
			return *f.Balance, true
		}
		if f.TotalCredits != nil {
			used := 0.0
			if f.TotalUsage != nil {
				used = *f.TotalUsage
			}
			return *f.TotalCredits - used, true
		}
		return 0, false
	}
	if value, ok := extract(res.Data); ok {
		return &Balance{Value: value, Unit: "USD"}, nil
	}
	if value, ok := extract(&res.creditFields); ok {
		return &Balance{Value: value, Unit: "USD"}, nil
	}
	return nil, errors.New("TokenRouter returned no balance")
}

// newAPIBalance reads the OpenAI-legacy billing endpoints new-api / one-api
// gateways expose: the subscription's hard limit is the total quota and the
// usage endpoint the amount used (in cents), so the balance is their
// difference. An unlimited token reports a sentinel limit and says nothing
// about the account.
func newAPIBalance(p *model.Provider) (*Balance, error) {
	base := strings.TrimRight(p.DefaultBaseURL(), "/")
	prefixes := []string{base}
	if !strings.HasSuffix(base, "/v1") {
		prefixes = append(prefixes, base+"/v1")
	}
	var lastErr error = &ErrBalanceUnsupported{"this provider has no balance API"}
	for _, prefix := range prefixes {
		var sub struct {
			Object       string  `json:"object"`
			HardLimitUSD float64 `json:"hard_limit_usd"`
		}
		if _, err := getBalanceJSON(prefix+"/dashboard/billing/subscription", bearer(p.Key), &sub); err != nil || sub.Object != "billing_subscription" {
			if err != nil {
				var upstream *UpstreamError
				if errors.As(err, &upstream) && upstream.Status != http.StatusNotFound {
					lastErr = err
				}
			}
			continue
		}
		if sub.HardLimitUSD >= unlimitedQuotaUSD {
			return nil, &ErrBalanceUnsupported{"this key has unlimited quota, so the account balance is not visible to it; set a quota on the key to track it"}
		}
		var usage struct {
			TotalUsage float64 `json:"total_usage"`
		}
		end := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
		if _, err := getBalanceJSON(prefix+"/dashboard/billing/usage?start_date=2000-01-01&end_date="+end, bearer(p.Key), &usage); err != nil {
			return nil, err
		}
		return &Balance{Value: sub.HardLimitUSD - usage.TotalUsage/100, Unit: "USD"}, nil
	}
	return nil, lastErr
}
