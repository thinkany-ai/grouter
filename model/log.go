package model

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CallLog records one external request to the relay API
type CallLog struct {
	ID                           int       `json:"id" gorm:"primaryKey;autoIncrement"`
	Model                        string    `json:"model" gorm:"size:255;index"`
	RouteName                    string    `json:"route_name" gorm:"size:255"` // set when the request resolved via a route
	UpstreamModel                string    `json:"upstream_model" gorm:"size:255"`
	ProviderID                   int       `json:"provider_id" gorm:"index"`
	ProviderModelID              int       `json:"provider_model_id" gorm:"index"` // atomic model that served the call; 0 on rows from before it was recorded
	ProviderName                 string    `json:"provider_name" gorm:"size:128"`
	ApiKeyID                     int       `json:"api_key_id" gorm:"index"`
	ApiKeyName                   string    `json:"api_key_name" gorm:"size:128"`
	AppName                      string    `json:"app_name" gorm:"size:128"`
	AppURL                       string    `json:"app_url" gorm:"size:512"`                     // from X-App-URL or Referer
	Async                        bool      `json:"async" gorm:"not null;default:false"`         // served as a background task (async: true)
	CallType                     string    `json:"call_type" gorm:"size:32;index;default:chat"` // model family, including "search" and "fetch"
	RequestID                    string    `json:"request_id" gorm:"size:64;index"`             // client-provided X-Request-Id or generated
	Stream                       bool      `json:"stream"`
	FirstTokenMs                 int64     `json:"first_token_ms"` // time to first streamed byte; 0 for non-streaming
	ImageCount                   int       `json:"image_count"`
	ImagePriceMicroUSD           int64     `json:"image_price_micro_usd"`
	VideoCount                   int       `json:"video_count"`
	VideoSeconds                 float64   `json:"video_seconds"` // total duration of the generated clips
	VideoPriceMicroUSD           int64     `json:"video_price_micro_usd"`
	VideoPriceMicroUSDPerSecond  int64     `json:"video_price_micro_usd_per_second"`
	PricingRule                  string    `json:"pricing_rule" gorm:"size:128"`
	PricingParams                string    `json:"pricing_params" gorm:"type:text"`
	PricingRates                 string    `json:"pricing_rates" gorm:"type:text"`
	PricingUsage                 string    `json:"pricing_usage" gorm:"type:text"`
	SellingPricingRule           string    `json:"selling_pricing_rule" gorm:"size:128"`
	SellingPricingParams         string    `json:"selling_pricing_params" gorm:"type:text"`
	SellingPricingRates          string    `json:"selling_pricing_rates" gorm:"type:text"`
	SellingPricingUsage          string    `json:"selling_pricing_usage" gorm:"type:text"`
	AudioCount                   int       `json:"audio_count"`
	AudioSeconds                 float64   `json:"audio_seconds"` // total duration of the generated audio
	AudioPriceMicroUSD           int64     `json:"audio_price_micro_usd"`
	AudioPriceMicroUSDPerSecond  int64     `json:"audio_price_micro_usd_per_second"`
	MusicCount                   int       `json:"music_count"`
	MusicSeconds                 float64   `json:"music_seconds"` // total duration of the generated tracks
	MusicPriceMicroUSD           int64     `json:"music_price_micro_usd"`
	MusicPriceMicroUSDPerSecond  int64     `json:"music_price_micro_usd_per_second"`
	BillingMode                  string    `json:"billing_mode" gorm:"size:32"`
	Credits                      int       `json:"credits"` // billable characters/credits; unit is selected by BillingMode
	CreditsEstimated             bool      `json:"credits_estimated"`
	CreditPriceMicroUSDPerK      int64     `json:"credit_price_micro_usd_per_k"`
	PromptTokens                 int       `json:"prompt_tokens"`
	CachedTokens                 int       `json:"cached_tokens"` // prompt tokens served from upstream cache
	CompletionTokens             int       `json:"completion_tokens"`
	TotalTokens                  int       `json:"total_tokens"`
	InputPriceMicroUSDPerM       int64     `json:"input_price_micro_usd_per_m"`
	CachedInputPriceMicroUSDPerM int64     `json:"cached_input_price_micro_usd_per_m"`
	OutputPriceMicroUSDPerM      int64     `json:"output_price_micro_usd_per_m"`
	MarkupBPS                    int       `json:"markup_bps"`
	UserGroupID                  int       `json:"user_group_id" gorm:"index"`
	UserGroupName                string    `json:"user_group_name" gorm:"size:128"`
	UserGroupMarkupBPS           int       `json:"user_group_markup_bps"`
	CostMicroUSD                 int64     `json:"cost_micro_usd"`
	LossRouted                   bool      `json:"loss_routed" gorm:"not null;default:false;index"` // served by a member priced above the selling price
	ChargedMicroUSD              int64     `json:"charged_micro_usd"`
	DurationMs                   int64     `json:"duration_ms"`
	TokensPerSecond              float64   `json:"tokens_per_second"`
	FinishReason                 string    `json:"finish_reason"`
	Status                       string    `json:"status" gorm:"size:32;index"` // "success" or "error"
	ErrorMessage                 string    `json:"error_message" gorm:"size:1024"`
	CreatedAt                    time.Time `json:"created_at" gorm:"index"`
}

func (CallLog) TableName() string {
	return "call_logs"
}

func CreateCallLog(l *CallLog) error {
	return DB.Transaction(func(tx *gorm.DB) error { return createCallLogTx(tx, l) })
}

func createCallLogTx(tx *gorm.DB, l *CallLog) error {
	var apiKey ApiKey
	if l.ApiKeyID > 0 {
		if err := tx.Select("user_id").First(&apiKey, l.ApiKeyID).Error; err != nil {
			return err
		}
		policy, err := getUserAccessPolicy(tx, apiKey.UserID)
		if err != nil {
			return err
		}
		l.UserGroupID = policy.UserGroupID
		l.UserGroupName = policy.UserGroupName
		l.UserGroupMarkupBPS = policy.MarkupBPS
		l.ChargedMicroUSD = ApplyUserGroupMarkup(l.ChargedMicroUSD, policy.MarkupBPS)
	} else {
		l.UserGroupMarkupBPS = DefaultMarkupBPS
	}

	if err := tx.Create(l).Error; err != nil {
		return err
	}
	if l.ApiKeyID <= 0 || l.ChargedMicroUSD <= 0 {
		return nil
	}
	wallet, err := ensureWallet(tx, apiKey.UserID)
	if err != nil {
		return err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(wallet, wallet.ID).Error; err != nil {
		return err
	}
	wallet.BalanceMicroUSD -= l.ChargedMicroUSD
	if err := tx.Save(wallet).Error; err != nil {
		return err
	}

	logID := l.ID
	return tx.Create(&WalletTransaction{
		WalletID:             wallet.ID,
		UserID:               apiKey.UserID,
		ApiKeyID:             l.ApiKeyID,
		Type:                 WalletTransactionUsage,
		AmountMicroUSD:       -l.ChargedMicroUSD,
		BalanceAfterMicroUSD: wallet.BalanceMicroUSD,
		CallLogID:            &logID,
	}).Error
}

// GetUserCallLog returns one call made with one of the user's API keys.
func GetUserCallLog(userID, id int) (*CallLog, error) {
	var l CallLog
	err := DB.Model(&CallLog{}).Select("call_logs.*").
		Joins("JOIN apikeys ON apikeys.id = call_logs.api_key_id").
		Where("apikeys.user_id = ? AND call_logs.id = ?", userID, id).
		First(&l).Error
	return &l, err
}

// CallLogFilter narrows a log listing; zero fields do not filter.
type CallLogFilter struct {
	Model    string
	ApiKeyID int
	AppName  string
	Since    *time.Time
	Until    *time.Time
}

func (f CallLogFilter) apply(query *gorm.DB) *gorm.DB {
	if f.Model != "" {
		query = query.Where("call_logs.model = ?", f.Model)
	}
	if f.ApiKeyID > 0 {
		query = query.Where("call_logs.api_key_id = ?", f.ApiKeyID)
	}
	if f.AppName != "" {
		query = query.Where("call_logs.app_name = ?", f.AppName)
	}
	if f.Since != nil {
		query = query.Where("call_logs.created_at >= ?", *f.Since)
	}
	if f.Until != nil {
		query = query.Where("call_logs.created_at < ?", *f.Until)
	}
	return query
}

func ListCallLogs(userID int, isAdmin bool, filter CallLogFilter, limit, offset int) ([]CallLog, int64, error) {
	var logs []CallLog
	var total int64
	query := DB.Model(&CallLog{})
	if !isAdmin {
		query = query.Joins("JOIN apikeys ON apikeys.id = call_logs.api_key_id").Where("apikeys.user_id = ?", userID)
	}
	query = filter.apply(query)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Select("call_logs.*").Order("call_logs.id DESC").Limit(limit).Offset(offset).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	return logs, total, nil
}

// ModelLatencyStats summarizes one atomic model's successful calls in a
// recent window. FirstTokenP50Ms covers streamed calls only (0 when none).
type ModelLatencyStats struct {
	ProviderModelID int     `json:"provider_model_id"`
	Requests        int     `json:"requests"`
	DurationP50Ms   float64 `json:"duration_p50_ms"`
	FirstTokenP50Ms float64 `json:"first_token_p50_ms"`
}

// GetModelLatencyStats returns median latencies of successful calls since a
// time, per serving atomic model.
func GetModelLatencyStats(since time.Time) ([]ModelLatencyStats, error) {
	var stats []ModelLatencyStats
	err := DB.Raw(`
		SELECT provider_model_id,
			COUNT(*) AS requests,
			COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms), 0) AS duration_p50_ms,
			COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY first_token_ms) FILTER (WHERE first_token_ms > 0), 0) AS first_token_p50_ms
		FROM call_logs
		WHERE provider_model_id > 0 AND status = 'success' AND created_at >= ?
		GROUP BY provider_model_id`, since).Scan(&stats).Error
	return stats, err
}

// ModelUsage is one model's share of a user's usage in a window.
type ModelUsage struct {
	Model            string `json:"model"`
	Requests         int64  `json:"requests"`
	Successes        int64  `json:"successes"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	ChargedMicroUSD  int64  `json:"charged_micro_usd"`
}

// GetUserUsage summarizes calls made with a user's API keys since a time,
// per model, most charged first. Amounts are what the user was charged;
// provider cost is deliberately left out.
func GetUserUsage(userID int, since time.Time) ([]ModelUsage, error) {
	var usage []ModelUsage
	err := DB.Model(&CallLog{}).
		Select(`call_logs.model AS model,
			COUNT(*) AS requests,
			COUNT(*) FILTER (WHERE call_logs.status = 'success') AS successes,
			COALESCE(SUM(call_logs.prompt_tokens), 0) AS prompt_tokens,
			COALESCE(SUM(call_logs.completion_tokens), 0) AS completion_tokens,
			COALESCE(SUM(call_logs.charged_micro_usd), 0) AS charged_micro_usd`).
		Joins("JOIN apikeys ON apikeys.id = call_logs.api_key_id").
		Where("apikeys.user_id = ? AND call_logs.created_at >= ?", userID, since).
		Group("call_logs.model").
		Order("charged_micro_usd DESC").
		Scan(&usage).Error
	return usage, err
}

// LogKeyOption is an API key that appears in a user's logs.
type LogKeyOption struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// CallLogFacets lists the models, API keys and apps found in a user's call
// logs, to offer as log filters. Deleted keys are kept with an empty name.
type CallLogFacets struct {
	Models  []string       `json:"models"`
	ApiKeys []LogKeyOption `json:"api_keys"`
	Apps    []string       `json:"apps"`
}

func GetCallLogFacets(userID int) (*CallLogFacets, error) {
	facets := &CallLogFacets{Models: []string{}, ApiKeys: []LogKeyOption{}, Apps: []string{}}
	scoped := func() *gorm.DB {
		return DB.Model(&CallLog{}).Joins("JOIN apikeys ON apikeys.id = call_logs.api_key_id").Where("apikeys.user_id = ?", userID)
	}
	if err := scoped().Where("call_logs.model <> ''").Distinct("call_logs.model").Order("call_logs.model").Pluck("call_logs.model", &facets.Models).Error; err != nil {
		return nil, err
	}
	if err := scoped().Where("call_logs.app_name <> ''").Distinct("call_logs.app_name").Order("call_logs.app_name").Pluck("call_logs.app_name", &facets.Apps).Error; err != nil {
		return nil, err
	}
	if err := scoped().Select("DISTINCT apikeys.id AS id, apikeys.name AS name").Order("apikeys.name").Scan(&facets.ApiKeys).Error; err != nil {
		return nil, err
	}
	return facets, nil
}
