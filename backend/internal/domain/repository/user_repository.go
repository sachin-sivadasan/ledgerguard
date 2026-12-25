package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

type UserRepository interface {
	FindByID(ctx context.Context, id uuid.UUID) (*entity.User, error)
	FindByFirebaseUID(ctx context.Context, firebaseUID string) (*entity.User, error)
	Create(ctx context.Context, user *entity.User) error
	Update(ctx context.Context, user *entity.User) error

	// UpdatePlanTier writes plan_tier ALONE, in a single targeted UPDATE, and
	// returns the tier it overwrote. Update above writes email, role,
	// plan_tier AND onboarding_completed_at together — fine for a profile
	// edit, but a Razorpay webhook changing only the tier has no business
	// touching the other three, and a FindByID-then-Update around it would
	// last-writer-wins across all four when two deliveries race.
	UpdatePlanTier(ctx context.Context, id uuid.UUID, tier valueobject.PlanTier) (previous valueobject.PlanTier, err error)
}
