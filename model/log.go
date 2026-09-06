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

func ListCallLogs(userID int, isAdmin bool, limit, offset int) ([]CallLog, int64, error) {
	var logs []CallLog
	var total int64
	query := DB.Model(&CallLog{})
	if !isAdmin {
		query = query.Joins("JOIN apikeys ON apikeys.id = call_logs.api_key_id").Where("apikeys.user_id = ?", userID)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Select("call_logs.*").Order("call_logs.id DESC").Limit(limit).Offset(offset).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	return logs, total, nil
}
