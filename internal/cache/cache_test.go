package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"rewardengine/internal/domain"
	"rewardengine/internal/local"
	"rewardengine/internal/store"
)

type fakeLoader struct {
	list  []*domain.Campaign
	err   error
	calls int
}

func (f *fakeLoader) ListCampaigns(_ context.Context, fl store.CampaignFilter) ([]*domain.Campaign, error) {
	f.calls++
	if len(fl.Statuses) != 1 || fl.Statuses[0] != domain.StatusActive {
		panic("cache must ask for active campaigns only")
	}
	return f.list, f.err
}

func cmp(id int64, prio int) *domain.Campaign {
	return &domain.Campaign{ID: id, Code: "C", Status: domain.StatusActive, Priority: prio, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: 1}}
}

func TestCache_LoadSortsAndSkipsInvalid(t *testing.T) {
	bad := cmp(3, 99)
	bad.Conditions = &domain.Condition{Type: "rule", Field: "amount", Operator: "??"}
	l := &fakeLoader{list: []*domain.Campaign{cmp(1, 1), cmp(2, 10), bad}}
	c := New(l, &local.Versioner{}, time.Second, nil)
	if len(c.Active()) != 0 {
		t.Fatal("empty before load")
	}
	if err := c.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	a := c.Active()
	if len(a) != 2 || a[0].Campaign.ID != 2 {
		t.Fatalf("got %d campaigns, first %d", len(a), a[0].Campaign.ID)
	}
}

func TestCache_RefreshOnVersionChange(t *testing.T) {
	ctx := context.Background()
	l := &fakeLoader{list: []*domain.Campaign{cmp(1, 1)}}
	v := &local.Versioner{}
	c := New(l, v, time.Second, nil)
	c.Load(ctx)
	c.Refresh(ctx)
	if l.calls != 1 {
		t.Fatalf("no change should not reload, calls=%d", l.calls)
	}
	v.Bump(ctx)
	l.list = append(l.list, cmp(2, 1))
	c.Refresh(ctx)
	if l.calls != 2 || len(c.Active()) != 2 {
		t.Fatalf("should reload after bump: calls=%d n=%d", l.calls, len(c.Active()))
	}
}

func TestCache_LoadErrorKeepsOldSnapshot(t *testing.T) {
	ctx := context.Background()
	l := &fakeLoader{list: []*domain.Campaign{cmp(1, 1)}}
	v := &local.Versioner{}
	c := New(l, v, 0, nil)
	c.Load(ctx)
	l.err = errors.New("db down")
	v.Bump(ctx)
	c.Refresh(ctx)
	if len(c.Active()) != 1 {
		t.Fatal("old snapshot must survive a failed reload")
	}
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	c.Run(cctx) // returns when ctx ends
}
