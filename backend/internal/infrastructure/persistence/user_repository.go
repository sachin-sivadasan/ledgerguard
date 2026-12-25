package persistence

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

type PostgresUserRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresUserRepository(pool *pgxpool.Pool) *PostgresUserRepository {
	return &PostgresUserRepository{pool: pool}
}

func (r *PostgresUserRepository) FindByID(ctx context.Context, id uuid.UUID) (*entity.User, error) {
	query := `
		SELECT id, firebase_uid, email, role, plan_tier, created_at, onboarding_completed_at
		FROM users
		WHERE id = $1
	`

	var user entity.User
	var role string
	var planTier string

	err := r.pool.QueryRow(ctx, query, id).Scan(
		&user.ID,
		&user.FirebaseUID,
		&user.Email,
		&role,
		&planTier,
		&user.CreatedAt,
		&user.OnboardingCompletedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, middleware.ErrUserNotFound
		}
		return nil, err
	}

	user.Role = valueobject.Role(role)
	user.PlanTier = valueobject.PlanTier(planTier)

	return &user, nil
}

func (r *PostgresUserRepository) FindByFirebaseUID(ctx context.Context, firebaseUID string) (*entity.User, error) {
	query := `
		SELECT id, firebase_uid, email, role, plan_tier, created_at, onboarding_completed_at
		FROM users
		WHERE firebase_uid = $1
	`

	var user entity.User
	var role string
	var planTier string

	err := r.pool.QueryRow(ctx, query, firebaseUID).Scan(
		&user.ID,
		&user.FirebaseUID,
		&user.Email,
		&role,
		&planTier,
		&user.CreatedAt,
		&user.OnboardingCompletedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, middleware.ErrUserNotFound
		}
		return nil, err
	}

	user.Role = valueobject.Role(role)
	user.PlanTier = valueobject.PlanTier(planTier)

	return &user, nil
}

func (r *PostgresUserRepository) Create(ctx context.Context, user *entity.User) error {
	query := `
		INSERT INTO users (id, firebase_uid, email, role, plan_tier, created_at, onboarding_completed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`

	_, err := r.pool.Exec(ctx, query,
		user.ID,
		user.FirebaseUID,
		user.Email,
		user.Role.String(),
		user.PlanTier.String(),
		user.CreatedAt,
		user.OnboardingCompletedAt,
	)

	return err
}

// UpdatePlanTier rewrites plan_tier alone and reports the tier it replaced.
//
// The read and the write are ONE statement, so there is no network round
// trip between "read the current tier" and "write the new one" for a
// second, concurrent delivery to land inside — the column written is always
// correct, and it is always the only column touched. That is strictly
// better than wrapping a FindByID-then-Update in SELECT ... FOR UPDATE: this
// has no lock to hold.
//
// What the single statement does NOT guarantee is that the reported
// "previous" value is the immediately-preceding one. Under READ COMMITTED,
// the FROM-subquery's SELECT evaluates against the statement's snapshot, but
// if another transaction concurrently updated this same row and committed
// first, Postgres re-evaluates the UPDATE against that newer row
// (EvalPlanQual) while the subquery keeps its original snapshot answer. Two
// overlapping deliveries for the SAME user can therefore both report the
// same pre-change old tier as "previous", even though one of them is
// actually overwriting the other's write. The column this method writes is
// still exactly right; only the audit trail's old_tier can be stale in that
// race, which is why it is a secondary, informational field and not
// anything correctness depends on.
func (r *PostgresUserRepository) UpdatePlanTier(ctx context.Context, id uuid.UUID, tier valueobject.PlanTier) (valueobject.PlanTier, error) {
	query := `
		UPDATE users AS u
		SET plan_tier = $2
		FROM (SELECT plan_tier FROM users WHERE id = $1) AS prev
		WHERE u.id = $1
		RETURNING prev.plan_tier
	`

	var previous string
	err := r.pool.QueryRow(ctx, query, id, tier.String()).Scan(&previous)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", middleware.ErrUserNotFound
		}
		return "", err
	}

	return valueobject.PlanTier(previous), nil
}

func (r *PostgresUserRepository) Update(ctx context.Context, user *entity.User) error {
	query := `
		UPDATE users
		SET email = $2,
			role = $3,
			plan_tier = $4,
			onboarding_completed_at = $5
		WHERE id = $1
	`

	_, err := r.pool.Exec(ctx, query,
		user.ID,
		user.Email,
		user.Role.String(),
		user.PlanTier.String(),
		user.OnboardingCompletedAt,
	)

	return err
}
