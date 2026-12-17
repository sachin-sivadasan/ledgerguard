package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// CreateOrganization used to be two independent writes. A failure between them
// left an organization with no members — and migration 000042's remedy keys on
// the ABSENCE of a membership row, which is exactly what the orphan looks like,
// so the repair would create a second org for the same user.
//
// Both writes now go through one repository call that owns the transaction.
func TestCreateOrganization_IsAtomic(t *testing.T) {
	svc, orgRepo, memberRepo, _, auditRepo := setupOrgService()
	orgRepo.createWithOwnerErr = errors.New("insert org_members: connection reset")

	org, err := svc.CreateOrganization(context.Background(), "Acme", uuid.New())
	if err == nil {
		t.Fatal("expected the failure to surface")
	}
	if org != nil {
		t.Error("an organization was returned despite the failure")
	}
	if len(orgRepo.orgs) != 0 {
		t.Errorf("%d orgs persisted; an org with no owner is the orphan state", len(orgRepo.orgs))
	}
	if len(memberRepo.members) != 0 {
		t.Errorf("%d members persisted", len(memberRepo.members))
	}
	if len(auditRepo.entries) != 0 {
		t.Errorf("%d audit rows written for an org that was never created", len(auditRepo.entries))
	}
}

// The ordinary path still creates both, and the creator is the OWNER.
func TestCreateOrganization_CreatesOrgAndOwnerTogether(t *testing.T) {
	svc, orgRepo, memberRepo, _, _ := setupOrgService()
	creatorID := uuid.New()

	org, err := svc.CreateOrganization(context.Background(), "Acme", creatorID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := orgRepo.orgs[org.ID]; !ok {
		t.Fatal("org not persisted")
	}

	var owner *entity.OrgMember
	for _, m := range memberRepo.members {
		if m.OrgID == org.ID && m.UserID == creatorID {
			owner = m
		}
	}
	if owner == nil {
		t.Fatal("creator was not added as a member")
	}
	if !owner.Role.CanManageAdmins() {
		t.Errorf("creator role = %v, want OWNER", owner.Role)
	}
}
