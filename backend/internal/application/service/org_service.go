package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

var (
	ErrMemberLimitReached = errors.New("organization member limit reached for current plan")
	// ErrWebhooksNotInPlan is its own value because a plan that does not
	// include webhooks is not a team that is too large. ConfigureWebhook
	// returned ErrMemberLimitReached — one error and one HTTP mapping for two
	// unrelated conditions, with a comment beside it admitting as much (F107).
	ErrWebhooksNotInPlan       = errors.New("webhooks are not included in the current plan")
	ErrAlreadyMember           = errors.New("user is already a member of this organization")
	ErrCannotRemoveOwner       = errors.New("cannot remove the organization owner")
	ErrCannotSuspendOwner      = errors.New("cannot suspend the organization owner")
	ErrCannotDemoteOwner       = errors.New("cannot change the organization owner's role")
	ErrInsufficientRole        = errors.New("insufficient role for this action")
	ErrInvitationExpired       = errors.New("invitation has expired")
	ErrInvitationNotPending    = errors.New("invitation is not in pending state")
	ErrInvitationEmailMismatch = errors.New("invitation email does not match the authenticated user")
	ErrMemberSuspended         = errors.New("member account is suspended")
	// Tenant isolation: the target was resolved by primary key and turned out to
	// belong to a different organization than the caller is acting in.
	ErrMemberNotInOrg     = errors.New("member does not belong to this organization")
	ErrInvitationNotInOrg = errors.New("invitation does not belong to this organization")
)

// OrgService handles organization management: create, invite, accept, suspend, remove.
type OrgService struct {
	orgRepo        repository.OrganizationRepository
	memberRepo     repository.MemberRepository
	invitationRepo repository.InvitationRepository
	auditService   *OrgAuditService
	emailSender    domainservice.EmailSender // optional; nil = no delivery (token still returned in the API response)
}

// SetEmailSender wires an email provider for invitation delivery. Until a real
// provider is configured this stays nil and the invite token is delivered via the
// API response (the frontend sends it); once set, InviteMember also emails the invite.

// recordAudit writes an org audit entry and reports a failure instead of
// discarding it.
//
// All eleven call sites in this file used to be `s.recordAudit(...)`.
// LogAction has always returned an error; it was simply thrown away, so an
// audit write could fail on every org operation and nothing anywhere would say
// so. A row that may never have been written, with nobody told, is the weak end
// of an audit trail — weaker than one that could in principle be edited.
//
// It logs rather than returning. These are non-destructive operations, and
// failing a member invite because its audit row did not persist would trade a
// missing record for a broken product. The one destructive path here —
// DeleteOrganization — is discussed at its call site and deliberately also only
// logs.
func (s *OrgService) recordAudit(ctx context.Context, orgID, actorID uuid.UUID, action, targetType string, targetID *uuid.UUID, metadata map[string]interface{}) {
	if err := s.auditService.LogAction(ctx, orgID, actorID, action, targetType, targetID, metadata); err != nil {
		logging.FromContext(ctx).Error("audit write failed; the action proceeded unrecorded",
			zap.String("action", action),
			zap.String("org_id", orgID.String()),
			zap.String("actor_id", actorID.String()),
			zap.Error(err))
	}
}

func (s *OrgService) SetEmailSender(sender domainservice.EmailSender) {
	s.emailSender = sender
}

func NewOrgService(
	orgRepo repository.OrganizationRepository,
	memberRepo repository.MemberRepository,
	invitationRepo repository.InvitationRepository,
	auditService *OrgAuditService,
) *OrgService {
	return &OrgService{
		orgRepo:        orgRepo,
		memberRepo:     memberRepo,
		invitationRepo: invitationRepo,
		auditService:   auditService,
	}
}

// CreateOrganization creates a new org and adds the creator as OWNER.
func (s *OrgService) CreateOrganization(ctx context.Context, name string, creatorID uuid.UUID) (*entity.Organization, error) {
	org := entity.NewOrganization(name, creatorID)
	// Suffix the slug with a short unique fragment so orgs whose names slugify
	// identically (e.g. two invalid-email signups → "my-organization", or
	// alice@a.com / alice@b.io) don't collide on the UNIQUE slug column. Slug is
	// not used for routing (orgs resolve by ID), so the suffix is cosmetic-only.
	// Cap the base so base(≤91) + "-" + 8-char fragment fits slug's VARCHAR(100).
	base := generateSlug(name)
	if len(base) > 91 {
		base = base[:91]
	}
	org.Slug = base + "-" + org.ID.String()[:8]

	// One transaction over both rows: an org with no members is an orphan that
	// migration 000042's repair cannot distinguish from a user with no org, so
	// it would create a second one.
	member := entity.NewOrgMember(org.ID, creatorID, valueobject.OrgRoleOwner, nil)
	if err := s.orgRepo.CreateWithOwner(ctx, org, member); err != nil {
		return nil, err
	}

	s.recordAudit(ctx, org.ID, creatorID, "org.created", "org", &org.ID, nil)

	return org, nil
}

// GetOrganization returns an org by ID.
func (s *OrgService) GetOrganization(ctx context.Context, orgID uuid.UUID) (*entity.Organization, error) {
	return s.orgRepo.FindByID(ctx, orgID)
}

// ListUserOrganizations returns all orgs a user belongs to.
func (s *OrgService) ListUserOrganizations(ctx context.Context, userID uuid.UUID) ([]*entity.OrgMember, error) {
	return s.memberRepo.FindByUserID(ctx, userID)
}

// UpdateOrganization updates org name/settings. Only OWNER can do this.
func (s *OrgService) UpdateOrganization(ctx context.Context, org *entity.Organization, actorID uuid.UUID) error {
	org.UpdatedAt = time.Now().UTC()
	if err := s.orgRepo.Update(ctx, org); err != nil {
		return err
	}
	s.recordAudit(ctx, org.ID, actorID, "org.updated", "org", &org.ID, nil)
	return nil
}

// DeleteOrganization deletes an org. Only OWNER can do this. CASCADE handles cleanup.
func (s *OrgService) DeleteOrganization(ctx context.Context, orgID, actorID uuid.UUID) error {
	s.recordAudit(ctx, orgID, actorID, "org.deleted", "org", &orgID, nil)
	return s.orgRepo.Delete(ctx, orgID)
}

// ListMembers returns all members of an org.
func (s *OrgService) ListMembers(ctx context.Context, orgID uuid.UUID) ([]*entity.OrgMember, error) {
	return s.memberRepo.FindByOrgID(ctx, orgID)
}

// InviteMember creates an invitation for a new member.
// Checks plan limits and duplicate membership.
func (s *OrgService) InviteMember(ctx context.Context, orgID uuid.UUID, email string, role valueobject.OrgRole, invitedBy uuid.UUID) (*entity.OrgInvitation, error) {
	// Check plan limits
	org, err := s.orgRepo.FindByID(ctx, orgID)
	if err != nil {
		return nil, err
	}

	count, err := s.memberRepo.CountByOrgID(ctx, orgID)
	if err != nil {
		return nil, err
	}

	// Count pending invitations toward the limit
	pending, err := s.invitationRepo.FindPendingByOrgID(ctx, orgID)
	if err != nil {
		return nil, err
	}

	if count+len(pending) >= org.MaxMembers() {
		return nil, ErrMemberLimitReached
	}

	token, err := generateToken()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().UTC().Add(7 * 24 * time.Hour) // 7 days
	invitation := entity.NewOrgInvitation(orgID, email, role, invitedBy, token, expiresAt)

	if err := s.invitationRepo.Create(ctx, invitation); err != nil {
		return nil, err
	}

	s.recordAudit(ctx, orgID, invitedBy, "member.invited", "invitation", &invitation.ID, map[string]interface{}{
		"email": email,
		"role":  string(role),
	})

	// Best-effort delivery: with a real EmailSender wired this emails the invite;
	// with the default nil/no-op it's skipped and the token is delivered via the API
	// response (the frontend sends it). Failure to email must not fail the invite.
	if s.emailSender != nil {
		msg := domainservice.EmailMessage{
			To:      email,
			Subject: "You've been invited to " + org.Name + " on LedgerGuard",
			Body: "You've been invited to join " + org.Name + " as " + string(role) +
				".\n\nAccept your invitation with this token: " + invitation.Token,
		}
		if err := s.emailSender.Send(ctx, msg); err != nil {
			logging.FromContext(ctx).Warn("Failed to send invitation email", zap.String("email", email), zap.Error(err))
		}
	}

	return invitation, nil
}

// AcceptInvitation processes an invitation token, creating a new member. The
// authenticated user's email must match the invited address — without this binding
// anyone holding the token could join the org as the invited role (invite-hijack).
func (s *OrgService) AcceptInvitation(ctx context.Context, token string, userID uuid.UUID, userEmail string) (*entity.OrgMember, error) {
	invitation, err := s.invitationRepo.FindByToken(ctx, token)
	if err != nil {
		return nil, err
	}

	// Email binding, checked first so a wrong-email caller can't probe invite state.
	if !strings.EqualFold(strings.TrimSpace(invitation.Email), strings.TrimSpace(userEmail)) {
		return nil, ErrInvitationEmailMismatch
	}

	if !invitation.Status.IsPending() {
		return nil, ErrInvitationNotPending
	}

	if invitation.IsExpired(time.Now().UTC()) {
		invitation.Status = valueobject.InvitationStatusExpired
		_ = s.invitationRepo.Update(ctx, invitation)
		return nil, ErrInvitationExpired
	}

	// Check if user is already a member
	existing, err := s.memberRepo.FindByOrgAndUser(ctx, invitation.OrgID, userID)
	if err == nil && existing != nil {
		return nil, ErrAlreadyMember
	}

	// Create member
	invitedBy := invitation.InvitedBy
	member := entity.NewOrgMember(invitation.OrgID, userID, invitation.Role, &invitedBy)
	if err := s.memberRepo.Create(ctx, member); err != nil {
		return nil, err
	}

	// Mark invitation as accepted
	invitation.Status = valueobject.InvitationStatusAccepted
	_ = s.invitationRepo.Update(ctx, invitation)

	s.recordAudit(ctx, invitation.OrgID, userID, "member.joined", "member", &member.ID, map[string]interface{}{
		"role": string(invitation.Role),
	})

	return member, nil
}

// RevokeInvitation cancels a pending invitation.
func (s *OrgService) RevokeInvitation(ctx context.Context, orgID, invitationID, actorID uuid.UUID) error {
	invitation, err := s.invitationRepo.FindByID(ctx, invitationID)
	if err != nil {
		return err
	}

	if invitation.OrgID != orgID {
		return ErrInvitationNotInOrg
	}

	if !invitation.Status.IsPending() {
		return ErrInvitationNotPending
	}

	invitation.Status = valueobject.InvitationStatusRevoked
	if err := s.invitationRepo.Update(ctx, invitation); err != nil {
		return err
	}

	s.recordAudit(ctx, orgID, actorID, "invitation.revoked", "invitation", &invitationID, nil)
	return nil
}

// RemoveMember removes a member from the org. Cannot remove OWNER.
func (s *OrgService) RemoveMember(ctx context.Context, orgID uuid.UUID, targetMemberID, actorID uuid.UUID) error {
	member, err := s.memberRepo.FindByID(ctx, targetMemberID)
	if err != nil {
		return err
	}

	if member.OrgID != orgID {
		return ErrMemberNotInOrg
	}

	if member.Role == valueobject.OrgRoleOwner {
		return ErrCannotRemoveOwner
	}

	if err := s.memberRepo.Delete(ctx, targetMemberID); err != nil {
		return err
	}

	s.recordAudit(ctx, orgID, actorID, "member.removed", "member", &targetMemberID, map[string]interface{}{
		"user_id": member.UserID.String(),
		"role":    string(member.Role),
	})

	return nil
}

// SuspendMember suspends a member. Cannot suspend OWNER.
func (s *OrgService) SuspendMember(ctx context.Context, orgID uuid.UUID, targetMemberID, actorID uuid.UUID) error {
	member, err := s.memberRepo.FindByID(ctx, targetMemberID)
	if err != nil {
		return err
	}

	if member.OrgID != orgID {
		return ErrMemberNotInOrg
	}

	if member.Role == valueobject.OrgRoleOwner {
		return ErrCannotSuspendOwner
	}

	member.Suspend(actorID)
	if err := s.memberRepo.Update(ctx, member); err != nil {
		return err
	}

	s.recordAudit(ctx, orgID, actorID, "member.suspended", "member", &targetMemberID, nil)
	return nil
}

// UnsuspendMember restores a suspended member to active status.
func (s *OrgService) UnsuspendMember(ctx context.Context, orgID uuid.UUID, targetMemberID, actorID uuid.UUID) error {
	member, err := s.memberRepo.FindByID(ctx, targetMemberID)
	if err != nil {
		return err
	}

	if member.OrgID != orgID {
		return ErrMemberNotInOrg
	}

	member.Unsuspend()
	if err := s.memberRepo.Update(ctx, member); err != nil {
		return err
	}

	s.recordAudit(ctx, orgID, actorID, "member.unsuspended", "member", &targetMemberID, nil)
	return nil
}

// ChangeRole updates a member's role. Only OWNER can change roles.
func (s *OrgService) ChangeRole(ctx context.Context, orgID uuid.UUID, targetMemberID, actorID uuid.UUID, newRole valueobject.OrgRole) error {
	member, err := s.memberRepo.FindByID(ctx, targetMemberID)
	if err != nil {
		return err
	}

	if member.OrgID != orgID {
		return ErrMemberNotInOrg
	}

	if member.Role == valueobject.OrgRoleOwner {
		return ErrCannotDemoteOwner
	}

	oldRole := member.Role
	member.Role = newRole
	if err := s.memberRepo.Update(ctx, member); err != nil {
		return err
	}

	s.recordAudit(ctx, orgID, actorID, "role.changed", "member", &targetMemberID, map[string]interface{}{
		"old_role": string(oldRole),
		"new_role": string(newRole),
	})

	return nil
}

// UpdateNotificationPrefs updates a member's notification preferences.
func (s *OrgService) UpdateNotificationPrefs(ctx context.Context, orgID, memberID uuid.UUID, prefs []byte) error {
	member, err := s.memberRepo.FindByID(ctx, memberID)
	if err != nil {
		return err
	}

	if member.OrgID != orgID {
		return ErrMemberNotInOrg
	}

	member.NotificationPrefs = prefs
	return s.memberRepo.Update(ctx, member)
}

// ConfigureWebhook sets the org webhook URL and generates a secret.
func (s *OrgService) ConfigureWebhook(ctx context.Context, orgID uuid.UUID, webhookURL string, actorID uuid.UUID) error {
	org, err := s.orgRepo.FindByID(ctx, orgID)
	if err != nil {
		return err
	}

	if !org.CanUseWebhooks() {
		return ErrWebhooksNotInPlan
	}

	org.WebhookURL = webhookURL
	if org.WebhookSecret == "" {
		secret, err := generateToken()
		if err != nil {
			return err
		}
		org.WebhookSecret = secret
	}

	org.UpdatedAt = time.Now().UTC()
	if err := s.orgRepo.Update(ctx, org); err != nil {
		return err
	}

	s.recordAudit(ctx, orgID, actorID, "webhook.configured", "org", &orgID, nil)
	return nil
}

// generateSlug creates a URL-safe slug from a name.
func generateSlug(name string) string {
	slug := strings.ToLower(name)
	slug = strings.ReplaceAll(slug, " ", "-")
	// Remove non-alphanumeric characters except hyphens
	var b strings.Builder
	for _, r := range slug {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// generateToken creates a cryptographically secure random token.
func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
