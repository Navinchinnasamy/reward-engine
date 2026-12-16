// Package store defines the persistence types shared by services and the
// SQL adapter, so services depend on these abstractions rather than on GORM.
package store

import (
	"time"

	"rewardengine/internal/domain"
)

// CampaignFilter narrows ListCampaigns.
type CampaignFilter struct {
	Statuses []domain.CampaignStatus
	Search   string
}

// AuditEntry is one change in a campaign's history.
type AuditEntry struct {
	ID         int64     `json:"id" gorm:"column:id;primaryKey;autoIncrement"`
	CampaignID int64     `json:"campaignId" gorm:"column:campaign_id"`
	Action     string    `json:"action" gorm:"column:audit_action"`
	Actor      string    `json:"actor" gorm:"column:actor"`
	Note       string    `json:"note,omitempty" gorm:"column:note"`
	Snapshot   string    `json:"snapshot,omitempty" gorm:"column:snapshot_json"`
	CreatedAt  time.Time `json:"createdAt" gorm:"column:created_at"`
}

// RewardFilter narrows SearchRewards.
type RewardFilter struct {
	UserID        string
	TransactionID string
	CampaignID    int64
	Status        string
	Limit         int
	Offset        int
}

// DayStat is one day of activity.
type DayStat struct {
	Day         string `json:"day"`
	Evaluations int64  `json:"evaluations"`
	Rewards     int64  `json:"rewards"`
	Cashback    int64  `json:"cashbackMinor"`
	Points      int64  `json:"points"`
	Cost        int64  `json:"costMinor"`
}

// CampaignStat is spend per campaign (reversed rewards excluded).
type CampaignStat struct {
	CampaignID int64 `json:"campaignId"`
	Rewards    int64 `json:"rewards"`
	Cashback   int64 `json:"cashbackMinor"`
	Points     int64 `json:"points"`
	Cost       int64 `json:"costMinor"`
}

// GroupStat is a count and cost per key (reward type or status).
type GroupStat struct {
	Key   string `json:"key" gorm:"column:grp_key"`
	Count int64  `json:"count" gorm:"column:cnt"`
	Cost  int64  `json:"costMinor" gorm:"column:cost"`
}
