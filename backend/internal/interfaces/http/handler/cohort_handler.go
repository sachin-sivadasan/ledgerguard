package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"go.uber.org/zap"
)

type CohortHandler struct {
	subscriptionRepo repository.SubscriptionRepository
	appRepo          repository.AppRepository
	partnerRepo      repository.PartnerAccountRepository
}

func NewCohortHandler(
	subscriptionRepo repository.SubscriptionRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *CohortHandler {
	return &CohortHandler{
		subscriptionRepo: subscriptionRepo,
		appRepo:          appRepo,
		partnerRepo:      partnerRepo,
	}
}

// GetCohorts returns cohort retention data for the specified app.
// GET /api/v1/apps/{appID}/cohorts?months=6
func (h *CohortHandler) GetCohorts(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	months := 6
	if m := r.URL.Query().Get("months"); m != "" {
		if parsed, err := strconv.Atoi(m); err == nil && parsed >= 2 && parsed <= 24 {
			months = parsed
		}
	}

	// Fetch all subscriptions for this app
	subscriptions, err := h.subscriptionRepo.FindByAppID(r.Context(), app.ID)
	if err != nil {
		writeCohortRepoError(r.Context(), w, "FindByAppID", err)
		return
	}

	now := time.Now()
	cohorts := buildCohorts(subscriptions, months, now)

	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writeCohortsCSV(r.Context(), w, cohorts)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"cohorts": cohorts,
	}); err != nil {
		logging.FromContext(r.Context()).Error("encode response failed", zap.Error(err))
	}
}

// writeCohortRepoError logs a repository failure and responds 503. This repo has no
// not-found sentinel — every error is an infrastructure failure (ADR-042), matching
// writeRetentionRepoError.
func writeCohortRepoError(ctx context.Context, w http.ResponseWriter, op string, err error) {
	logging.FromContext(ctx).Error("repo error", zap.String("op", op), zap.Error(err))
	apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// writeCohortsCSV writes the cohort retention heatmap as a CSV attachment. The header
// is cohort,initialStores,M0..M(maxMonths-1) — one month column per month of the
// longest-lived cohort. Ragged rows (a cohort with fewer months) are padded with empty
// strings so every row has the same column count. Uses encoding/csv for correct escaping.
func writeCohortsCSV(ctx context.Context, w http.ResponseWriter, cohorts []entity.CohortData) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="cohorts.csv"`)

	maxMonths := 0
	for _, c := range cohorts {
		if len(c.RetentionPcts) > maxMonths {
			maxMonths = len(c.RetentionPcts)
		}
	}

	header := make([]string, 0, 2+maxMonths)
	header = append(header, "cohort", "initialStores")
	for m := 0; m < maxMonths; m++ {
		header = append(header, "M"+strconv.Itoa(m))
	}

	cw := csv.NewWriter(w)
	_ = cw.Write(header)
	for _, c := range cohorts {
		row := make([]string, 0, len(header))
		row = append(row, c.CohortMonth, strconv.Itoa(c.InitialStores))
		for m := 0; m < maxMonths; m++ {
			if m < len(c.RetentionPcts) {
				row = append(row, strconv.FormatFloat(c.RetentionPcts[m], 'f', 1, 64))
			} else {
				row = append(row, "") // pad ragged row
			}
		}
		_ = cw.Write(row)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("write CSV failed", zap.Error(err))
	}
}

// buildCohorts groups subscriptions by creation month and calculates retention.
func buildCohorts(subscriptions []*entity.Subscription, months int, now time.Time) []entity.CohortData {
	// Group subscriptions by cohort month (creation month)
	type cohortEntry struct {
		month         string
		monthTime     time.Time
		subscriptions []*entity.Subscription
	}

	cohortMap := map[string]*cohortEntry{}
	cutoffMonth := time.Date(now.Year(), now.Month()-time.Month(months-1), 1, 0, 0, 0, 0, time.UTC)

	for _, sub := range subscriptions {
		// Cohort = the subscription's real start month (StartDate() = ActivatedAt, NOT the
		// record-created CreatedAt which resets on every ledger rebuild).
		start := sub.StartDate()
		cohortMonth := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
		if cohortMonth.Before(cutoffMonth) {
			continue
		}
		key := fmt.Sprintf("%d-%02d", cohortMonth.Year(), cohortMonth.Month())
		if cohortMap[key] == nil {
			cohortMap[key] = &cohortEntry{month: key, monthTime: cohortMonth}
		}
		cohortMap[key].subscriptions = append(cohortMap[key].subscriptions, sub)
	}

	// Sort cohorts chronologically
	sortedKeys := make([]string, 0, len(cohortMap))
	for k := range cohortMap {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)

	// Calculate retention for each cohort
	result := make([]entity.CohortData, 0, len(sortedKeys))
	for _, key := range sortedKeys {
		entry := cohortMap[key]
		initial := len(entry.subscriptions)
		if initial == 0 {
			continue
		}

		// Calculate months elapsed since cohort month
		monthsElapsed := monthsBetween(entry.monthTime, now)

		retentionPcts := make([]float64, 0, monthsElapsed+1)
		for m := 0; m <= monthsElapsed; m++ {
			// M0 is the cohort baseline: every member signed up this month, so it is
			// 100% by definition. Measuring activity at the month's 1st instant would
			// wrongly exclude the (typical) subs created mid-month.
			if m == 0 {
				retentionPcts = append(retentionPcts, 100)
				continue
			}
			// For M1+, measure activity at the 1st of (cohort month + m).
			checkDate := entry.monthTime.AddDate(0, m, 0)
			active := 0
			for _, sub := range entry.subscriptions {
				if isActiveAt(sub, checkDate) {
					active++
				}
			}
			pct := float64(active) / float64(initial) * 100
			retentionPcts = append(retentionPcts, pct)
		}

		result = append(result, entity.CohortData{
			CohortMonth:   key,
			InitialStores: initial,
			RetentionPcts: retentionPcts,
		})
	}

	return result
}

func monthsBetween(from, to time.Time) int {
	years := to.Year() - from.Year()
	months := int(to.Month()) - int(from.Month())
	return years*12 + months
}

// isActiveAt checks if a subscription was still active at the given date. It returns
// false if the sub had not yet started at date (StartDate after date); a non-churned sub
// (safe/at-risk) is treated as active; a churned sub is active until its churn date.
func isActiveAt(sub *entity.Subscription, date time.Time) bool {
	// If the subscription started after the check date, it wasn't active yet.
	if sub.StartDate().After(date) {
		return false
	}

	// If subscription is currently active (safe or at-risk), it was active at this date.
	if sub.RiskState == valueobject.RiskStateSafe ||
		sub.RiskState == valueobject.RiskStateOneCycleMissed ||
		sub.RiskState == valueobject.RiskStateTwoCyclesMissed {
		return true
	}

	// For churned subscriptions, it was active up to its churn date. Use the
	// deterministic expected-charge/last-charge date (churnedDateOf) rather than
	// UpdatedAt, which every sync/ledger rebuild bumps (§8 determinism). Fall back to
	// UpdatedAt only when no charge dates are known.
	if sub.RiskState == valueobject.RiskStateChurned {
		churnDate := churnedDateOf(sub)
		if churnDate == nil {
			return sub.UpdatedAt.After(date)
		}
		return churnDate.After(date)
	}

	return true
}
