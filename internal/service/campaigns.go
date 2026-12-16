// Package service holds the application use cases. Each service declares
// the small interfaces it needs (Interface Segregation), so storage, Redis
// and HTTP stay replaceable.
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"rewardengine/internal/domain"
	"rewardengine/internal/reward"
	"rewardengine/internal/rules"
	"rewardengine/internal/store"
)

// CampaignRepo is the storage a CampaignService needs.
type CampaignRepo interface {
	CreateCampaign(ctx context.Context, c *domain.Campaign) error
	UpdateCampaign(ctx context.Context, c *domain.Campaign, expectedVersion int) error
	GetCampaign(ctx context.Context, id int64) (*domain.Campaign, error)
	ListCampaigns(ctx context.Context, f store.CampaignFilter) ([]*domain.Campaign, error)
	AddAudit(ctx context.Context, e *store.AuditEntry) error
	ListAudit(ctx context.Context, campaignID int64) ([]store.AuditEntry, error)
}

// ChangeNotifier tells other pods that campaigns changed.
type ChangeNotifier interface {
	Bump(ctx context.Context) error
}

// Reloader refreshes this pod's campaign cache right away.
type Reloader interface {
	Load(ctx context.Context) error
}

// Validator checks a whole campaign: basics, rules and reward.
type Validator struct {
	Rewards *reward.Registry
}

// Validate returns every problem found, or nil.
func (v Validator) Validate(c *domain.Campaign) error {
	ve := &domain.ValidationError{}
	ve.Merge("", c.ValidateBasics())
	if _, errs := rules.Compile(c.Conditions); len(errs) > 0 {
		ve.Merge("", errs)
	}
	ve.Merge("reward", v.Rewards.Validate(c.Reward))
	return ve.OrNil()
}

// ApprovalPolicy configures maker-checker.
type ApprovalPolicy struct {
	Required          bool
	AllowSelfApproval bool
}

// CampaignService manages campaigns and their lifecycle.
type CampaignService struct {
	Repo      CampaignRepo
	Validator Validator
	Approval  ApprovalPolicy
	Notifier  ChangeNotifier
	Reloader  Reloader
	Now       func() time.Time
}

// Campaign lifecycle actions.
const (
	ActionSubmit  = "submit"  // DRAFT -> PENDING_APPROVAL (or ACTIVE when approval is off)
	ActionApprove = "approve" // PENDING_APPROVAL -> ACTIVE
	ActionReject  = "reject"  // PENDING_APPROVAL -> DRAFT
	ActionPause   = "pause"   // ACTIVE -> PAUSED
	ActionResume  = "resume"  // PAUSED -> ACTIVE
	ActionEnd     = "end"     // ACTIVE | PAUSED -> ENDED
	ActionArchive = "archive" // DRAFT | PAUSED | ENDED -> ARCHIVED
)

func (s *CampaignService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}

// Validate checks a campaign without saving it.
func (s *CampaignService) Validate(c *domain.Campaign) error { return s.Validator.Validate(c) }

// Create saves a new campaign as DRAFT.
func (s *CampaignService) Create(ctx context.Context, actor string, c *domain.Campaign) (*domain.Campaign, error) {
	normalize(c)
	if err := s.Validator.Validate(c); err != nil {
		return nil, err
	}
	now := s.now()
	c.ID, c.Status, c.Version = 0, domain.StatusDraft, 1
	c.CreatedBy, c.UpdatedBy, c.ApprovedBy = actor, actor, ""
	c.CreatedAt, c.UpdatedAt = now, now
	if err := s.Repo.CreateCampaign(ctx, c); err != nil {
		return nil, err
	}
	s.audit(ctx, c, "CREATED", actor, "")
	return c, nil
}

// Update replaces the editable fields. Editing a live campaign sends it back
// for approval when maker-checker is on.
func (s *CampaignService) Update(ctx context.Context, actor string, id int64, in *domain.Campaign, expectedVersion int) (*domain.Campaign, error) {
	cur, err := s.Repo.GetCampaign(ctx, id)
	if err != nil {
		return nil, err
	}
	if cur.Status == domain.StatusArchived || cur.Status == domain.StatusEnded {
		return nil, fmt.Errorf("a %s campaign cannot be edited: %w", strings.ToLower(string(cur.Status)), domain.ErrInvalidState)
	}
	normalize(in)
	upd := *cur
	upd.Code, upd.Name, upd.Description = in.Code, in.Name, in.Description
	upd.Priority, upd.Exclusive, upd.StartAt, upd.EndAt = in.Priority, in.Exclusive, in.StartAt, in.EndAt
	upd.Conditions, upd.Reward, upd.Budget, upd.Nth = in.Conditions, in.Reward, in.Budget, in.Nth
	upd.Schedule, upd.Expiry, upd.Tags = in.Schedule, in.Expiry, in.Tags
	if err := s.Validator.Validate(&upd); err != nil {
		return nil, err
	}
	note := ""
	if s.Approval.Required && (cur.Status == domain.StatusActive || cur.Status == domain.StatusPaused) {
		upd.Status = domain.StatusPendingApproval
		upd.ApprovedBy = ""
		note = "edited while live; needs approval again"
	}
	if cur.Status == domain.StatusPendingApproval {
		upd.ApprovedBy = ""
	}
	upd.UpdatedBy, upd.UpdatedAt = actor, s.now()
	if err := s.Repo.UpdateCampaign(ctx, &upd, expectedVersion); err != nil {
		return nil, err
	}
	s.audit(ctx, &upd, "UPDATED", actor, note)
	s.changed(ctx, cur.Status == domain.StatusActive || upd.Status == domain.StatusActive)
	return &upd, nil
}

// Transition applies a lifecycle action.
func (s *CampaignService) Transition(ctx context.Context, actor string, id int64, action, note string, expectedVersion int) (*domain.Campaign, error) {
	c, err := s.Repo.GetCampaign(ctx, id)
	if err != nil {
		return nil, err
	}
	if expectedVersion == 0 {
		expectedVersion = c.Version
	}
	from := c.Status
	to, err := s.next(c, actor, action)
	if err != nil {
		return nil, err
	}
	if to == domain.StatusActive && from != domain.StatusPaused {
		if err := s.Validator.Validate(c); err != nil {
			return nil, err
		}
		if c.EndAt != nil && !c.EndAt.After(s.now()) {
			return nil, fmt.Errorf("campaign end date has passed: %w", domain.ErrInvalidState)
		}
	}
	c.Status = to
	if action == ActionApprove || (action == ActionSubmit && to == domain.StatusActive) {
		c.ApprovedBy = actor
	}
	if action == ActionReject {
		c.ApprovedBy = ""
	}
	c.UpdatedBy, c.UpdatedAt = actor, s.now()
	if err := s.Repo.UpdateCampaign(ctx, c, expectedVersion); err != nil {
		return nil, err
	}
	s.audit(ctx, c, strings.ToUpper(action), actor, note)
	s.changed(ctx, from == domain.StatusActive || to == domain.StatusActive)
	return c, nil
}

func (s *CampaignService) next(c *domain.Campaign, actor, action string) (domain.CampaignStatus, error) {
	bad := func() (domain.CampaignStatus, error) {
		return "", fmt.Errorf("cannot %s a campaign that is %s: %w", action, c.Status, domain.ErrInvalidState)
	}
	switch action {
	case ActionSubmit:
		if c.Status != domain.StatusDraft {
			return bad()
		}
		if s.Approval.Required {
			return domain.StatusPendingApproval, nil
		}
		return domain.StatusActive, nil
	case ActionApprove:
		if c.Status != domain.StatusPendingApproval {
			return bad()
		}
		if !s.Approval.AllowSelfApproval && strings.EqualFold(actor, c.UpdatedBy) {
			return "", fmt.Errorf("maker-checker: %s made the last change, so another person must approve: %w", actor, domain.ErrForbidden)
		}
		return domain.StatusActive, nil
	case ActionReject:
		if c.Status != domain.StatusPendingApproval {
			return bad()
		}
		return domain.StatusDraft, nil
	case ActionPause:
		if c.Status != domain.StatusActive {
			return bad()
		}
		return domain.StatusPaused, nil
	case ActionResume:
		if c.Status != domain.StatusPaused {
			return bad()
		}
		return domain.StatusActive, nil
	case ActionEnd:
		if c.Status != domain.StatusActive && c.Status != domain.StatusPaused {
			return bad()
		}
		return domain.StatusEnded, nil
	case ActionArchive:
		if c.Status != domain.StatusDraft && c.Status != domain.StatusPaused && c.Status != domain.StatusEnded {
			return bad()
		}
		return domain.StatusArchived, nil
	}
	return "", fmt.Errorf("unknown action %q: %w", action, domain.ErrInvalidState)
}

// Clone copies a campaign into a new DRAFT with a new code.
func (s *CampaignService) Clone(ctx context.Context, actor string, id int64, code, name string) (*domain.Campaign, error) {
	src, err := s.Repo.GetCampaign(ctx, id)
	if err != nil {
		return nil, err
	}
	cp := *src
	cp.Code = code
	cp.Name = name
	if cp.Name == "" {
		cp.Name = src.Name + " (copy)"
	}
	c, err := s.Create(ctx, actor, &cp)
	if err == nil {
		s.audit(ctx, c, "CLONED", actor, "from "+src.Code)
	}
	return c, err
}

// Get returns one campaign.
func (s *CampaignService) Get(ctx context.Context, id int64) (*domain.Campaign, error) {
	return s.Repo.GetCampaign(ctx, id)
}

// List returns campaigns matching a filter.
func (s *CampaignService) List(ctx context.Context, f store.CampaignFilter) ([]*domain.Campaign, error) {
	return s.Repo.ListCampaigns(ctx, f)
}

// Audit returns a campaign's history.
func (s *CampaignService) Audit(ctx context.Context, id int64) ([]store.AuditEntry, error) {
	return s.Repo.ListAudit(ctx, id)
}

func (s *CampaignService) audit(ctx context.Context, c *domain.Campaign, action, actor, note string) {
	snap, _ := json.Marshal(c)
	_ = s.Repo.AddAudit(ctx, &store.AuditEntry{CampaignID: c.ID, Action: action, Actor: actor, Note: note, Snapshot: string(snap), CreatedAt: s.now()})
}

func (s *CampaignService) changed(ctx context.Context, affectsLive bool) {
	if !affectsLive {
		return
	}
	if s.Notifier != nil {
		_ = s.Notifier.Bump(ctx)
	}
	if s.Reloader != nil {
		_ = s.Reloader.Load(ctx)
	}
}

func normalize(c *domain.Campaign) {
	c.Code = strings.ToUpper(strings.TrimSpace(c.Code))
	c.Name = strings.TrimSpace(c.Name)
	if c.Nth.Mode == "" {
		c.Nth.Mode = domain.NthNone
	}
	if c.Nth.Enabled() && c.Nth.Scope == "" {
		c.Nth.Scope = domain.ScopeLifetime
	}
	if c.Schedule.Mode == "" {
		c.Schedule.Mode = domain.ReleaseInstant
	}
	if c.Expiry.Mode == "" {
		c.Expiry.Mode = domain.ExpiryNever
	}
}
