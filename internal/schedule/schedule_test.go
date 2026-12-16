package schedule

import (
	"testing"
	"time"

	"rewardengine/internal/domain"
)

var ist, _ = time.LoadLocation("Asia/Kolkata")
var issued = time.Date(2026, 12, 16, 10, 0, 0, 0, ist)

func TestReleaseAt(t *testing.T) {
	c := Calculator{Loc: ist}
	fixed := time.Date(2026, 12, 25, 0, 0, 0, 0, ist)
	past := time.Date(2026, 1, 1, 0, 0, 0, 0, ist)
	end := time.Date(2027, 1, 31, 0, 0, 0, 0, ist)
	cases := []struct {
		name string
		cmp  domain.Campaign
		want time.Time
	}{
		{"instant default", domain.Campaign{}, issued},
		{"instant", domain.Campaign{Schedule: domain.ScheduleConfig{Mode: domain.ReleaseInstant}}, issued},
		{"delayed 7", domain.Campaign{Schedule: domain.ScheduleConfig{Mode: domain.ReleaseDelayed, DelayDays: 7}}, issued.AddDate(0, 0, 7)},
		{"fixed date", domain.Campaign{Schedule: domain.ScheduleConfig{Mode: domain.ReleaseFixedDate, Date: &fixed}}, fixed},
		{"fixed date in past -> now", domain.Campaign{Schedule: domain.ScheduleConfig{Mode: domain.ReleaseFixedDate, Date: &past}}, issued},
		{"end of month", domain.Campaign{Schedule: domain.ScheduleConfig{Mode: domain.ReleaseEndOfMonth}}, time.Date(2026, 12, 31, 23, 59, 59, 0, ist)},
		{"end of campaign", domain.Campaign{EndAt: &end, Schedule: domain.ScheduleConfig{Mode: domain.ReleaseEndOfCampaign}}, end},
		{"end of campaign missing end", domain.Campaign{Schedule: domain.ScheduleConfig{Mode: domain.ReleaseEndOfCampaign}}, issued},
	}
	for _, tc := range cases {
		if got := c.ReleaseAt(&tc.cmp, issued); !got.Equal(tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestExpiresAt(t *testing.T) {
	c := Calculator{Loc: ist}
	fixed := time.Date(2027, 3, 31, 0, 0, 0, 0, ist)
	if c.ExpiresAt(&domain.Campaign{}, issued) != nil {
		t.Error("default should never expire")
	}
	if got := c.ExpiresAt(&domain.Campaign{Expiry: domain.ExpiryConfig{Mode: domain.ExpiryDaysAfter, Days: 30}}, issued); !got.Equal(issued.AddDate(0, 0, 30)) {
		t.Errorf("days after: %v", got)
	}
	if got := c.ExpiresAt(&domain.Campaign{Expiry: domain.ExpiryConfig{Mode: domain.ExpiryFixedDate, Date: &fixed}}, issued); !got.Equal(fixed) {
		t.Errorf("fixed: %v", got)
	}
	if c.ExpiresAt(&domain.Campaign{Expiry: domain.ExpiryConfig{Mode: domain.ExpiryFixedDate}}, issued) != nil {
		t.Error("fixed without date should be nil")
	}
	feb := time.Date(2028, 2, 10, 0, 0, 0, 0, ist)
	if got := c.ExpiresAt(&domain.Campaign{Expiry: domain.ExpiryConfig{Mode: domain.ExpiryEndOfMonth}}, feb); !got.Equal(time.Date(2028, 2, 29, 23, 59, 59, 0, ist)) {
		t.Errorf("leap-year month end: %v", got)
	}
}

func TestInitialStatus(t *testing.T) {
	now := issued
	later := now.Add(time.Hour)
	earlier := now.Add(-time.Hour)
	if InitialStatus(now, now, nil) != domain.RewardAvailable {
		t.Error("instant should be available")
	}
	if InitialStatus(now, later, nil) != domain.RewardPending {
		t.Error("future should be pending")
	}
	if InitialStatus(now, now, &earlier) != domain.RewardExpired {
		t.Error("past expiry should be expired")
	}
}

func TestWindowKeys_UsesTimezone(t *testing.T) {
	// 20:00 UTC on 31 Dec is already 1 Jan in India
	d, m := WindowKeys(time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC), ist)
	if d != "20270101" || m != "202701" {
		t.Errorf("got %s %s", d, m)
	}
	d, _ = WindowKeys(time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC), nil)
	if d != "20261231" {
		t.Errorf("nil loc: %s", d)
	}
}
