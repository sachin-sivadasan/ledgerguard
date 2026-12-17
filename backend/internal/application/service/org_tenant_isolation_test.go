package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// Every member-management entry point resolved its target by primary key and
// never checked the target belonged to the org the caller is acting in. An
// org-A admin holding an org-B member's UUID could remove, suspend, unsuspend
// or demote them — and the action was audited into org B's log, so org B's
// owner would see one of their own admins did it.
func TestMemberManagement_RejectsTargetFromAnotherOrg(t *testing.T) {
	svc, _, memberRepo, _, auditRepo := setupOrgService()
	ctx := context.Background()

	attackerOrg := uuid.New()
	victimOrg := uuid.New()
	actorID := uuid.New()

	victim := &entity.OrgMember{
		ID:     uuid.New(),
		OrgID:  victimOrg,
		UserID: uuid.New(),
		Role:   valueobject.OrgRoleAdmin,
	}
	memberRepo.members[victim.ID] = victim

	calls := map[string]func() error{
		"RemoveMember":    func() error { return svc.RemoveMember(ctx, attackerOrg, victim.ID, actorID) },
		"SuspendMember":   func() error { return svc.SuspendMember(ctx, attackerOrg, victim.ID, actorID) },
		"UnsuspendMember": func() error { return svc.UnsuspendMember(ctx, attackerOrg, victim.ID, actorID) },
		"ChangeRole": func() error {
			return svc.ChangeRole(ctx, attackerOrg, victim.ID, actorID, valueobject.OrgRoleViewer)
		},
		"UpdateNotificationPrefs": func() error {
			return svc.UpdateNotificationPrefs(ctx, attackerOrg, victim.ID, []byte(`{"x":1}`))
		},
	}

	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			before := *victim

			err := call()
			if !errors.Is(err, ErrMemberNotInOrg) {
				t.Errorf("err = %v, want ErrMemberNotInOrg", err)
			}

			if _, stillThere := memberRepo.members[victim.ID]; !stillThere {
				t.Error("the other org's member was deleted")
			}
			if victim.Role != before.Role {
				t.Errorf("role changed to %v", victim.Role)
			}
			if victim.SuspendedAt != before.SuspendedAt {
				t.Error("suspension state changed")
			}
			if len(auditRepo.entries) != 0 {
				t.Errorf("%d audit rows written for a rejected action", len(auditRepo.entries))
			}
		})
	}
}

// RevokeInvitation took no org at all: it read the org off the invitation it
// was handed, so any org admin could cancel any other org's pending invitation
// and the audit row landed in the victim's log.
func TestRevokeInvitation_RejectsAnotherOrgsInvitation(t *testing.T) {
	svc, _, _, invRepo, auditRepo := setupOrgService()
	ctx := context.Background()

	attackerOrg := uuid.New()
	victimOrg := uuid.New()

	inv := &entity.OrgInvitation{
		ID:     uuid.New(),
		OrgID:  victimOrg,
		Email:  "invited@example.com",
		Status: valueobject.InvitationStatusPending,
	}
	invRepo.invitations[inv.ID] = inv

	err := svc.RevokeInvitation(ctx, attackerOrg, inv.ID, uuid.New())
	if !errors.Is(err, ErrInvitationNotInOrg) {
		t.Errorf("err = %v, want ErrInvitationNotInOrg", err)
	}
	if inv.Status != valueobject.InvitationStatusPending {
		t.Errorf("status = %v, want it left pending", inv.Status)
	}
	if len(auditRepo.entries) != 0 {
		t.Errorf("%d audit rows written for a rejected action", len(auditRepo.entries))
	}
}

// The check must not break the ordinary path.
func TestMemberManagement_AllowsTargetInTheSameOrg(t *testing.T) {
	svc, _, memberRepo, _, _ := setupOrgService()
	ctx := context.Background()

	orgID := uuid.New()
	member := &entity.OrgMember{
		ID:     uuid.New(),
		OrgID:  orgID,
		UserID: uuid.New(),
		Role:   valueobject.OrgRoleViewer,
	}
	memberRepo.members[member.ID] = member

	if err := svc.SuspendMember(ctx, orgID, member.ID, uuid.New()); err != nil {
		t.Fatalf("suspend in the same org: %v", err)
	}
	if member.SuspendedAt == nil {
		t.Error("member was not suspended")
	}
	if err := svc.RemoveMember(ctx, orgID, member.ID, uuid.New()); err != nil {
		t.Fatalf("remove in the same org: %v", err)
	}
	if _, stillThere := memberRepo.members[member.ID]; stillThere {
		t.Error("member was not removed")
	}
}
