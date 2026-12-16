// Package schedule works out when a reward becomes available and when it expires.
package schedule

import (
	"time"

	"rewardengine/internal/domain"
)

// Calculator computes release and expiry times in a business time zone
// (Asia/Kolkata by default), so "end of month" means the local month end.
type Calculator struct {
	Loc *time.Location
}

// endOfMonth returns the last instant of t's month in loc (23:59:59).
func endOfMonth(t time.Time, loc *time.Location) time.Time {
	lt := t.In(loc)
	firstNext := time.Date(lt.Year(), lt.Month()+1, 1, 0, 0, 0, 0, loc)
	return firstNext.Add(-time.Second)
}

// ReleaseAt returns when a reward issued at issuedAt becomes available.
func (c Calculator) ReleaseAt(cmp *domain.Campaign, issuedAt time.Time) time.Time {
	switch cmp.Schedule.Mode {
	case domain.ReleaseDelayed:
		return issuedAt.AddDate(0, 0, cmp.Schedule.DelayDays)
	case domain.ReleaseFixedDate:
		if cmp.Schedule.Date != nil && cmp.Schedule.Date.After(issuedAt) {
			return *cmp.Schedule.Date
		}
	case domain.ReleaseEndOfMonth:
		return endOfMonth(issuedAt, c.loc())
	case domain.ReleaseEndOfCampaign:
		if cmp.EndAt != nil && cmp.EndAt.After(issuedAt) {
			return *cmp.EndAt
		}
	}
	return issuedAt
}

// ExpiresAt returns when an available reward expires, or nil if never.
func (c Calculator) ExpiresAt(cmp *domain.Campaign, availableAt time.Time) *time.Time {
	var t time.Time
	switch cmp.Expiry.Mode {
	case domain.ExpiryDaysAfter:
		t = availableAt.AddDate(0, 0, cmp.Expiry.Days)
	case domain.ExpiryFixedDate:
		if cmp.Expiry.Date == nil {
			return nil
		}
		t = *cmp.Expiry.Date
	case domain.ExpiryEndOfMonth:
		t = endOfMonth(availableAt, c.loc())
	default:
		return nil
	}
	return &t
}

// InitialStatus is PENDING when the release is in the future, otherwise
// AVAILABLE, or EXPIRED if the expiry has already passed (fixed dates).
func InitialStatus(now, availableAt time.Time, expiresAt *time.Time) domain.RewardStatus {
	if expiresAt != nil && !expiresAt.After(now) {
		return domain.RewardExpired
	}
	if availableAt.After(now) {
		return domain.RewardPending
	}
	return domain.RewardAvailable
}

func (c Calculator) loc() *time.Location {
	if c.Loc == nil {
		return time.UTC
	}
	return c.Loc
}

// WindowKeys returns the day (yyyymmdd) and month (yyyymm) of t in loc;
// used to name daily and monthly budget and counter windows.
func WindowKeys(t time.Time, loc *time.Location) (day, month string) {
	if loc == nil {
		loc = time.UTC
	}
	lt := t.In(loc)
	return lt.Format("20060102"), lt.Format("200601")
}
