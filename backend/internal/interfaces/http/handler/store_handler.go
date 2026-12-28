package handler

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

type StoreHandler struct {
	subscriptionRepo repository.SubscriptionRepository
	txRepo           repository.TransactionRepository
	appEventRepo     repository.AppEventRepository // optional; nil-tolerant
	partnerRepo      repository.PartnerAccountRepository
	appRepo          repository.AppRepository
}

func NewStoreHandler(
	subscriptionRepo repository.SubscriptionRepository,
	txRepo repository.TransactionRepository,
	appEventRepo repository.AppEventRepository,
	partnerRepo repository.PartnerAccountRepository,
	appRepo repository.AppRepository,
) *StoreHandler {
	return &StoreHandler{
		subscriptionRepo: subscriptionRepo,
		txRepo:           txRepo,
		appEventRepo:     appEventRepo,
		partnerRepo:      partnerRepo,
		appRepo:          appRepo,
	}
}

// List returns a paginated, deduplicated list of stores for an app, enriched with risk and LTV.
// GET /api/v1/apps/{appID}/stores
// Query params: page (default 1), pageSize (default 20, max 100), search
func (h *StoreHandler) List(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	subs, err := h.subscriptionRepo.FindByAppID(r.Context(), app.ID)
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch subscriptions")
		return
	}

	now := time.Now().UTC()

	// Use the PERSISTED, reconciled risk_state (from the sync pipeline's cancel-trap
	// reconciliation) for each store's badge/health — the same source as the Risk
	// and Subscriptions pages. Do NOT re-run RiskEngine.ClassifyAll here: its naive
	// status→risk rule would re-churn cancel-trap stores and diverge (STORE-1 /
	// RISK-1b).

	// Real install / last-interaction dates come from the app-event stream (keyed
	// by myshopify domain for charged shops); subscription business dates are the
	// fallback. CreatedAt/UpdatedAt are record timestamps reset on every rebuild,
	// so they must NOT be used as install/interaction dates (STORE-2).
	var eventDates map[string]storeDates
	if h.appEventRepo != nil {
		if events, err := h.appEventRepo.FindByAppID(r.Context(), app.ID); err == nil {
			eventDates = buildStoreDatesFromEvents(events)
		}
	}

	// Group subscriptions by domain, tracking real signals (business start date,
	// most-recent charge) separately from the record UpdatedAt fallback so the
	// rebuild timestamp never masquerades as a real interaction date.
	type storeInfo struct {
		domain     string
		riskState  valueobject.RiskState
		subStart   time.Time  // min business start date across the domain's subs
		lastCharge *time.Time // max recurring-charge date across the domain's subs
		updatedAt  time.Time  // max record UpdatedAt (last-resort fallback)
	}
	storeMap := make(map[string]*storeInfo)
	for _, sub := range subs {
		domain := sub.MyshopifyDomain
		if domain == "" {
			continue
		}
		subStart := sub.StartDate()
		existing, ok := storeMap[domain]
		if !ok {
			existing = &storeInfo{domain: domain, riskState: sub.RiskState, subStart: subStart, updatedAt: sub.UpdatedAt}
			storeMap[domain] = existing
		} else {
			if riskPriority(sub.RiskState) > riskPriority(existing.riskState) {
				existing.riskState = sub.RiskState
			}
			if subStart.Before(existing.subStart) {
				existing.subStart = subStart
			}
			if sub.UpdatedAt.After(existing.updatedAt) {
				existing.updatedAt = sub.UpdatedAt
			}
		}
		if sub.LastRecurringChargeDate != nil && (existing.lastCharge == nil || sub.LastRecurringChargeDate.After(*existing.lastCharge)) {
			existing.lastCharge = sub.LastRecurringChargeDate
		}
	}

	// Calculate LTV per domain from transactions (last 3 years)
	from := now.AddDate(-3, 0, 0)
	txs, _ := h.txRepo.FindByAppID(r.Context(), app.ID, from, now)
	ltvMap := make(map[string]int64)
	for _, tx := range txs {
		ltvMap[tx.MyshopifyDomain] += tx.NetAmountCents
	}

	type storeJSON struct {
		ID                 string   `json:"id"`
		ShopDomain         string   `json:"shop_domain"`
		InstalledAppIDs    []string `json:"installed_app_ids"`
		HealthScore        int      `json:"health_score"`
		LifetimeValueCents int64    `json:"lifetime_value_cents"`
		FirstInstallDate   string   `json:"first_install_date"`
		LastInteraction    string   `json:"last_interaction"`
		RiskState          string   `json:"risk_state"`
	}

	// Build sorted list of all stores
	allStores := make([]storeJSON, 0, len(storeMap))
	for domain, info := range storeMap {
		ed := eventDates[domain] // zero-value when the shop has no events
		firstInstall := resolveFirstInstall(ed.firstInstall, info.subStart)
		lastInteraction := resolveLastInteraction(ed.lastInteraction, info.lastCharge, info.updatedAt)
		allStores = append(allStores, storeJSON{
			ID:                 domain,
			ShopDomain:         domain,
			InstalledAppIDs:    []string{app.ID.String()},
			HealthScore:        healthScoreFromRisk(info.riskState),
			LifetimeValueCents: ltvMap[domain],
			FirstInstallDate:   firstInstall.Format(time.RFC3339),
			LastInteraction:    lastInteraction.Format(time.RFC3339),
			RiskState:          string(info.riskState),
		})
	}
	sort.Slice(allStores, func(i, j int) bool {
		return allStores[i].ShopDomain < allStores[j].ShopDomain
	})

	// Apply search filter
	search := strings.ToLower(r.URL.Query().Get("search"))
	if search != "" {
		filtered := make([]storeJSON, 0)
		for _, s := range allStores {
			if strings.Contains(strings.ToLower(s.ShopDomain), search) {
				filtered = append(filtered, s)
			}
		}
		allStores = filtered
	}

	// Pagination
	page := 1
	pageSize := 20
	if s := r.URL.Query().Get("page"); s != "" {
		if parsed, err := strconv.Atoi(s); err == nil && parsed > 0 {
			page = parsed
		}
	}
	if s := r.URL.Query().Get("pageSize"); s != "" {
		if parsed, err := strconv.Atoi(s); err == nil && parsed > 0 && parsed <= 100 {
			pageSize = parsed
		}
	}

	total := len(allStores)
	totalPages := (total + pageSize - 1) / pageSize
	start := (page - 1) * pageSize
	end := start + pageSize
	if start > total {
		start = total
	}
	if end > total {
		end = total
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"stores":     allStores[start:end],
		"total":      total,
		"page":       page,
		"pageSize":   pageSize,
		"totalPages": totalPages,
	})
}

func riskPriority(rs valueobject.RiskState) int {
	switch rs {
	case valueobject.RiskStateSafe:
		return 0
	case valueobject.RiskStateOneCycleMissed:
		return 1
	case valueobject.RiskStateTwoCyclesMissed:
		return 2
	case valueobject.RiskStateChurned:
		return 3
	default:
		return 0
	}
}

func healthScoreFromRisk(rs valueobject.RiskState) int {
	switch rs {
	case valueobject.RiskStateSafe:
		return 90
	case valueobject.RiskStateOneCycleMissed:
		return 50
	case valueobject.RiskStateTwoCyclesMissed:
		return 25
	case valueobject.RiskStateChurned:
		return 10
	default:
		return 50
	}
}
