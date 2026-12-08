package models

import (
	"time"

	"go.laravel.com/db"

	"dispatcher/railway"
)

type RailwayCredentials struct {
	ID             int64     `json:"id"`
	ClientID       string    `json:"clientId"`
	ClientSecret   string    `json:"clientSecret"`
	AccessToken    string    `json:"accessToken"`
	RefreshToken   string    `json:"refreshToken"`
	TokenExpiresAt time.Time `json:"tokenExpiresAt"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (RailwayCredentials) TableName() string {
	return "railway_credentials"
}

func (c RailwayCredentials) OAuthClient() railway.OAuthClient {
	return railway.OAuthClient{ID: c.ClientID, Secret: c.ClientSecret}
}

type TemplateSnapshot struct {
	ID         int64     `json:"id"`
	SampledAt  time.Time `json:"sampledAt"`
	TemplateID string    `json:"templateId"`
	Name       string    `json:"name"`
	Code       string    `json:"code"`
	Status     string    `json:"status"`

	TotalDeployments        *int64   `json:"totalDeployments"`
	ActiveDeployments       *int64   `json:"activeDeployments"`
	DeploymentsLast90Days   *int64   `json:"deploymentsLast90Days" db:"deployments_last90_days"`
	TotalEarnings           *float64 `json:"totalEarnings"`
	EarningsLast90Days      *float64 `json:"earningsLast90Days" db:"earnings_last90_days"`
	EarningsLast30Days      *float64 `json:"earningsLast30Days" db:"earnings_last30_days"`
	TemplateHealth          *float64 `json:"templateHealth"`
	SupportHealth           *float64 `json:"supportHealth"`
	EligibleForSupportBonus *bool    `json:"eligibleForSupportBonus"`

	Health         *float64 `json:"health"`
	SupportSolved  *float64 `json:"supportSolved"`
	SupportCsat    *float64 `json:"supportCsat"`
	Projects       int64    `json:"projects"`
	RecentProjects int64    `json:"recentProjects"`
	ActiveProjects int64    `json:"activeProjects"`
	TotalPayout    float64  `json:"totalPayout"`
}

type Payout struct {
	ID          string    `json:"id"`
	CreatedAt   time.Time `json:"createdAt"`
	AmountCents int64     `json:"amountCents"`
	Status      string    `json:"status"`
	Kind        string    `json:"kind"`
	Destination string    `json:"destination"`
	AccountID   string    `json:"-"`
	SyncedAt    time.Time `json:"-"`
}

func (p Payout) IsVoid() bool {
	switch p.Status {
	case "FAILED", "CANCELLED", "CANCELED", "REJECTED":
		return true
	default:
		return false
	}
}

const AutoWithdrawSettingsID int64 = 1

type AutoWithdrawSettings struct {
	ID                  int64     `json:"-"`
	Enabled             bool      `json:"enabled"`
	WithdrawalAccountID string    `json:"withdrawalAccountId"`
	Schedule            string    `json:"schedule"`
	UpdatedAt           time.Time `json:"-"`
}

func (AutoWithdrawSettings) TableName() string {
	return "auto_withdraw_settings"
}

type NotificationTarget struct {
	ID              int64                      `json:"id"`
	Name            string                     `json:"name"`
	Kind            string                     `json:"kind"`
	URL             string                     `json:"url"`
	Headers         db.JSON[map[string]string] `json:"headers" db:"headers_json"`
	BodyTemplate    string                     `json:"bodyTemplate"`
	Enabled         bool                       `json:"enabled"`
	OnPayout        bool                       `json:"onPayout"`
	OnHealthDrop    bool                       `json:"onHealthDrop"`
	OnWeeklySummary bool                       `json:"onWeeklySummary"`
	CreatedAt       time.Time                  `json:"createdAt"`
	UpdatedAt       time.Time                  `json:"updatedAt"`
}
