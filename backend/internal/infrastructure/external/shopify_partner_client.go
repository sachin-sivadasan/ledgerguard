package external

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// Rate limiting errors
var (
	ErrRateLimited      = errors.New("rate limited by Shopify Partner API")
	ErrMaxRetriesExceed = errors.New("max retries exceeded for Shopify Partner API request")
)

// PartnerApp represents a Shopify app from the Partner API
type PartnerApp struct {
	ID   string `json:"id"`   // Shopify GID (e.g., "gid://partners/App/12345")
	Name string `json:"name"` // App name
}

// RateLimiterConfig configures rate limiting behavior
type RateLimiterConfig struct {
	RequestsPerSecond float64       // Target requests per second (default: 4)
	BurstSize         int           // Burst capacity (default: 4)
	MaxRetries        int           // Max retry attempts (default: 3)
	BaseBackoff       time.Duration // Base backoff duration (default: 1s)
	MaxBackoff        time.Duration // Max backoff duration (default: 30s)
}

// DefaultRateLimiterConfig returns sensible defaults for Shopify Partner API
func DefaultRateLimiterConfig() RateLimiterConfig {
	return RateLimiterConfig{
		RequestsPerSecond: 4,                // Shopify's documented rate
		BurstSize:         4,                // Allow small bursts
		MaxRetries:        3,                // Retry up to 3 times
		BaseBackoff:       time.Second,      // Start with 1s backoff
		MaxBackoff:        30 * time.Second, // Max 30s backoff
	}
}

// tokenBucket implements a simple token bucket rate limiter
type tokenBucket struct {
	mu         sync.Mutex
	tokens     float64
	maxTokens  float64
	refillRate float64 // tokens per second
	lastRefill time.Time
	// waitSeconds, when set, accumulates the time callers spend blocked in
	// wait() below (not the fast-path cost of acquiring an available
	// token). Protected by mu like every other field here, because
	// setWaitRecorder can run concurrently with wait() from another
	// goroutine sharing this bucket (getLimiterForPartner re-resolves and
	// re-sets it on every call, cache hit or not).
	waitSeconds prometheus.Counter
}

func newTokenBucket(tokensPerSecond float64, burst int) *tokenBucket {
	return &tokenBucket{
		tokens:     float64(burst),
		maxTokens:  float64(burst),
		refillRate: tokensPerSecond,
		lastRefill: time.Now(),
	}
}

// setWaitRecorder attaches (or clears, with nil) the counter that wait()
// reports blocked time to. Safe to call concurrently with wait().
func (tb *tokenBucket) setWaitRecorder(c prometheus.Counter) {
	tb.mu.Lock()
	tb.waitSeconds = c
	tb.mu.Unlock()
}

// wait blocks until a token is available or context is cancelled. Time spent
// actually blocked (tokens exhausted on arrival) is reported to waitSeconds,
// if one is attached; a token available on arrival reports nothing, so the
// counter measures contention, not call volume.
func (tb *tokenBucket) wait(ctx context.Context) error {
	start := time.Now()
	blocked := false
	defer func() {
		if !blocked {
			return
		}
		tb.mu.Lock()
		counter := tb.waitSeconds
		tb.mu.Unlock()
		if counter != nil {
			counter.Add(time.Since(start).Seconds())
		}
	}()

	for {
		tb.mu.Lock()
		tb.refill()

		if tb.tokens >= 1 {
			tb.tokens--
			tb.mu.Unlock()
			return nil
		}

		// Calculate wait time until next token
		waitTime := time.Duration(float64(time.Second) / tb.refillRate)
		tb.mu.Unlock()
		blocked = true

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitTime):
			// Continue to try again
		}
	}
}

func (tb *tokenBucket) refill() {
	now := time.Now()
	elapsed := now.Sub(tb.lastRefill).Seconds()
	tb.tokens = math.Min(tb.maxTokens, tb.tokens+elapsed*tb.refillRate)
	tb.lastRefill = now
}

// partnerAPIVersion is the Shopify Partner API version used for all GraphQL calls
// (single source of truth). 2025-07 fell out of support (Shopify returned
// {"errors":[{"message":"Invalid API version"}]} with a 404), so this must track a
// currently-supported version — 2026-04 is the current stable per shopify.dev/docs/api/partner.
// Bump DELIBERATELY and re-validate the queries against the new schema. See future.md.
const partnerAPIVersion = "2026-04"

// ShopifyPartnerClient handles communication with Shopify Partner API
type ShopifyPartnerClient struct {
	httpClient  *http.Client
	baseURL     string
	rateLimiter *tokenBucket            // Deprecated: single limiter for backward compat
	limiters    map[string]*tokenBucket // Per-partner rate limiters keyed by org ID
	limiterMu   sync.RWMutex            // Protects limiters map
	config      RateLimiterConfig
	// rateLimitWait, when set, is the counter token buckets report blocked
	// time to, labeled by partner_org_id. nil is a valid, common state (no
	// metrics.Registry wired) and every caller must tolerate it.
	rateLimitWait *prometheus.CounterVec
	// partnerLimiter, when set (WithPartnerRateLimiter), is the fleet-wide
	// limiter executeWithRetry uses instead of the in-process map/rateLimiter
	// above. nil means no Redis was available at startup — ROLE=all, local
	// dev, or any deployment with no Redis — and executeWithRetry falls back
	// to the legacy in-process tokenBucket logic, which this field does not
	// replace or remove.
	partnerLimiter PartnerRateLimiter
}

// ShopifyPartnerClientOption is a functional option for configuring the client
type ShopifyPartnerClientOption func(*ShopifyPartnerClient)

// WithRateLimiterConfig sets custom rate limiter configuration
func WithRateLimiterConfig(config RateLimiterConfig) ShopifyPartnerClientOption {
	return func(c *ShopifyPartnerClient) {
		c.config = config
		c.rateLimiter = newTokenBucket(config.RequestsPerSecond, config.BurstSize)
	}
}

// WithBaseURL overrides the Partner API base URL (for mock server).
func WithBaseURL(url string) ShopifyPartnerClientOption {
	return func(c *ShopifyPartnerClient) {
		c.baseURL = url
		zap.L().Info("shopify partner base URL overridden", zap.String("url", url))
	}
}

// WithRequestsPerSecond sets the rate limit for Partner API calls.
// This is used for per-partner rate limiting (each partner gets their own limiter).
func WithRequestsPerSecond(rps float64) ShopifyPartnerClientOption {
	return func(c *ShopifyPartnerClient) {
		if rps > 0 {
			c.config.RequestsPerSecond = rps
			c.config.BurstSize = int(rps) // Burst size equals RPS
			if c.config.BurstSize < 1 {
				c.config.BurstSize = 1
			}
			// Update global limiter for backward compatibility
			c.rateLimiter = newTokenBucket(rps, c.config.BurstSize)
			zap.L().Info("shopify partner rate limit configured", zap.Float64("requests_per_second", rps))
		}
	}
}

// WithRateLimitWaitMetric attaches a CounterVec (labeled "partner_org_id")
// that every token bucket this client creates or resolves — the global
// fallback and every per-partner bucket from getLimiterForPartner — reports
// blocked time to. Deliberately typed as *prometheus.CounterVec rather than
// metrics.Registry: this package must not import metrics (it would be the
// only direction of that dependency and metrics has no other reason to know
// about Shopify at all).
func WithRateLimitWaitMetric(counter *prometheus.CounterVec) ShopifyPartnerClientOption {
	return func(c *ShopifyPartnerClient) {
		c.rateLimitWait = counter
	}
}

// WithPartnerRateLimiter installs a fleet-wide PartnerRateLimiter (in
// practice, a RedisRateLimiter) in place of the legacy in-process
// map/tokenBucket, so every process sharing the given backing store
// respects one budget per org — see PartnerRateLimiter's doc comment for
// why that is a correctness requirement for running more than one worker.
// Not setting this option (no Redis at startup) keeps the legacy in-process
// behavior.
func WithPartnerRateLimiter(limiter PartnerRateLimiter) ShopifyPartnerClientOption {
	return func(c *ShopifyPartnerClient) {
		c.partnerLimiter = limiter
	}
}

// NewShopifyPartnerClient creates a new client with rate limiting
func NewShopifyPartnerClient(opts ...ShopifyPartnerClientOption) *ShopifyPartnerClient {
	config := DefaultRateLimiterConfig()
	c := &ShopifyPartnerClient{
		httpClient:  &http.Client{Timeout: 30 * time.Second},
		baseURL:     "https://partners.shopify.com",
		rateLimiter: newTokenBucket(config.RequestsPerSecond, config.BurstSize),
		limiters:    make(map[string]*tokenBucket),
		config:      config,
	}

	for _, opt := range opts {
		opt(c)
	}

	return c
}

// waitCounterFor resolves the blocked-time counter for orgID, or nil if no
// metric was attached (WithRateLimitWaitMetric not passed). Resolved lazily
// at call time, not at option-application time, so it is correct regardless
// of the order NewShopifyPartnerClient's options run in.
func (c *ShopifyPartnerClient) waitCounterFor(orgID string) prometheus.Counter {
	if c.rateLimitWait == nil {
		return nil
	}
	label := orgID
	if label == "" {
		label = "unknown"
	}
	return c.rateLimitWait.WithLabelValues(label)
}

// getLimiterForPartner returns the rate limiter for a specific partner (org ID).
// Creates a new limiter if one doesn't exist for this partner.
func (c *ShopifyPartnerClient) getLimiterForPartner(orgID string) *tokenBucket {
	// Fast path: read lock
	c.limiterMu.RLock()
	if limiter, ok := c.limiters[orgID]; ok {
		c.limiterMu.RUnlock()
		limiter.setWaitRecorder(c.waitCounterFor(orgID))
		return limiter
	}
	c.limiterMu.RUnlock()

	// Slow path: write lock to create new limiter
	c.limiterMu.Lock()
	defer c.limiterMu.Unlock()

	// Double-check after acquiring write lock
	if limiter, ok := c.limiters[orgID]; ok {
		limiter.setWaitRecorder(c.waitCounterFor(orgID))
		return limiter
	}

	// Create new limiter for this partner
	limiter := newTokenBucket(c.config.RequestsPerSecond, c.config.BurstSize)
	limiter.setWaitRecorder(c.waitCounterFor(orgID))
	c.limiters[orgID] = limiter
	zap.L().Info("created rate limiter for partner",
		zap.String("org_id", orgID),
		zap.Float64("requests_per_second", c.config.RequestsPerSecond),
		zap.Int("burst", c.config.BurstSize))
	return limiter
}

// partnerRateLimiter returns the fleet-wide limiter installed via
// WithPartnerRateLimiter, or the legacy in-process adapter if none was set
// — e.g. ROLE=all / local dev with no Redis, and every pre-existing test
// that constructs a ShopifyPartnerClient directly without it.
func (c *ShopifyPartnerClient) partnerRateLimiter() PartnerRateLimiter {
	if c.partnerLimiter != nil {
		return c.partnerLimiter
	}
	return &legacyInProcessLimiter{c: c}
}

// executeWithRetry executes an HTTP request with rate limiting and exponential backoff
func (c *ShopifyPartnerClient) executeWithRetry(ctx context.Context, req *http.Request) (*http.Response, []byte, error) {
	var lastErr error

	// Use default config if not initialized (for backward compatibility in tests)
	maxRetries := c.config.MaxRetries
	if c.rateLimiter == nil && maxRetries == 0 {
		maxRetries = 0 // No retries when rate limiter not initialized
	}

	// orgID drives both which bucket Wait blocks on and which bucket a 429
	// penalizes (decision 6: empty orgID — e.g. anything reached through
	// AppHandler, which never sets one — still gets a real, shared limiter
	// via legacyInProcessLimiter/RedisRateLimiter's own empty-org handling,
	// not skipped).
	orgID := c.getOrganizationID(ctx)
	limiter := c.partnerRateLimiter()

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if err := limiter.Wait(ctx, orgID); err != nil {
			return nil, nil, err
		}

		// Execute request. Clone per attempt AND rewind the body: the body is a
		// bytes.Reader that's consumed on the first Do, so a retry (after a 429/5xx backoff)
		// would otherwise POST an EMPTY body — which Cloudflare rejects with 400 Bad Request.
		// GetBody (set by http.NewRequest for a bytes.Reader body) returns a fresh reader.
		attemptReq := req.Clone(ctx)
		if req.GetBody != nil {
			freshBody, gerr := req.GetBody()
			if gerr != nil {
				return nil, nil, fmt.Errorf("failed to rewind request body: %w", gerr)
			}
			attemptReq.Body = freshBody
		}
		resp, err := c.httpClient.Do(attemptReq)
		if err != nil {
			lastErr = err
			logging.FromContext(ctx).Warn("shopify API request failed",
				zap.Int("attempt", attempt+1),
				zap.Int("max_attempts", c.config.MaxRetries+1),
				zap.Error(err))
			if attempt < c.config.MaxRetries {
				c.backoff(ctx, attempt)
				continue
			}
			break
		}

		// Read body
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}

		// Check for rate limiting (429) or server errors (5xx)
		if resp.StatusCode == http.StatusTooManyRequests {
			logging.FromContext(ctx).Warn("shopify API rate limited, backing off",
				zap.Int("attempt", attempt+1),
				zap.Int("max_attempts", c.config.MaxRetries+1))
			lastErr = ErrRateLimited

			// Decision 5: a 429 penalizes the whole fleet sharing this
			// org's bucket, not just this attempt/process — otherwise a
			// Redis-backed bucket is only a token bucket that happens to
			// live in Redis. Retry-After, when Shopify sends one, is also
			// the fleet-wide penalty duration; c.config.BaseBackoff is the
			// floor when it does not.
			penalty := c.config.BaseBackoff
			var retryAfterDuration time.Duration
			var haveRetryAfter bool
			if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
				if seconds, perr := time.ParseDuration(retryAfter + "s"); perr == nil {
					retryAfterDuration = seconds
					haveRetryAfter = true
					penalty = seconds
				}
			}
			if penalizer, ok := limiter.(RateLimitPenalizer); ok {
				if perr := penalizer.Penalize(ctx, orgID, penalty); perr != nil {
					logging.FromContext(ctx).Warn("partner rate limiter: failed to apply fleet-wide 429 penalty",
						zap.Error(perr))
				}
			}

			if attempt < c.config.MaxRetries {
				if haveRetryAfter {
					time.Sleep(retryAfterDuration)
					continue
				}
				c.backoff(ctx, attempt)
				continue
			}
			break
		}

		if resp.StatusCode >= 500 {
			logging.FromContext(ctx).Warn("shopify API server error",
				zap.Int("status_code", resp.StatusCode),
				zap.Int("attempt", attempt+1),
				zap.Int("max_attempts", c.config.MaxRetries+1))
			lastErr = fmt.Errorf("server error: %d", resp.StatusCode)
			if attempt < c.config.MaxRetries {
				c.backoff(ctx, attempt)
				continue
			}
			break
		}

		// Success or client error (don't retry 4xx except 429)
		return resp, body, nil
	}

	if lastErr != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrMaxRetriesExceed, lastErr)
	}
	return nil, nil, ErrMaxRetriesExceed
}

// backoff performs exponential backoff with jitter
func (c *ShopifyPartnerClient) backoff(ctx context.Context, attempt int) {
	// Exponential backoff: base * 2^attempt
	backoff := c.config.BaseBackoff * time.Duration(1<<uint(attempt))
	if backoff > c.config.MaxBackoff {
		backoff = c.config.MaxBackoff
	}

	// Add jitter (±25%)
	jitter := time.Duration(float64(backoff) * 0.25 * (0.5 - float64(time.Now().UnixNano()%100)/100))
	backoff += jitter

	logging.FromContext(ctx).Warn("backing off before retry", zap.Duration("backoff", backoff))

	select {
	case <-ctx.Done():
	case <-time.After(backoff):
	}
}

// FetchApps retrieves all apps for the given partner organization
func (c *ShopifyPartnerClient) FetchApps(ctx context.Context, organizationID, accessToken string) ([]PartnerApp, error) {
	// Fetch transactions and extract apps from AppSubscriptionSale
	query := `
		query {
			transactions(first: 100) {
				edges {
					node {
						id
						... on AppSubscriptionSale {
							app {
								id
								name
							}
						}
						... on AppUsageSale {
							app {
								id
								name
							}
						}
						... on AppOneTimeSale {
							app {
								id
								name
							}
						}
					}
				}
			}
		}
	`
	_ = organizationID

	url := fmt.Sprintf("%s/%s/api/%s/graphql.json", c.baseURL, organizationID, partnerAPIVersion)
	logging.FromContext(ctx).Info("fetching apps",
		zap.String("url", url),
		zap.String("org_id", organizationID),
		zap.Int("token_length", len(accessToken)))

	reqBody, err := json.Marshal(map[string]string{
		"query": query,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal query: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Shopify-Access-Token", accessToken)

	// Use rate-limited execution with retry
	resp, body, err := c.executeWithRetry(ctx, req)
	if err != nil {
		logging.FromContext(ctx).Error("partner API request failed", zap.Error(err))
		return nil, fmt.Errorf("failed to execute request: %w", err)
	}

	logging.FromContext(ctx).Info("partner API response",
		zap.Int("status_code", resp.StatusCode),
		zap.Int("body_length", len(body)))

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Data struct {
			Transactions struct {
				Edges []struct {
					Node struct {
						ID  string `json:"id"`
						App *struct {
							ID   string `json:"id"`
							Name string `json:"name"`
						} `json:"app,omitempty"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"transactions"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	if len(result.Errors) > 0 {
		return nil, fmt.Errorf("graphql error: %s", result.Errors[0].Message)
	}

	// Extract unique apps from transactions
	appMap := make(map[string]PartnerApp)
	for _, edge := range result.Data.Transactions.Edges {
		if edge.Node.App != nil && edge.Node.App.ID != "" {
			appMap[edge.Node.App.ID] = PartnerApp{
				ID:   edge.Node.App.ID,
				Name: edge.Node.App.Name,
			}
		}
	}

	apps := make([]PartnerApp, 0, len(appMap))
	for _, app := range appMap {
		apps = append(apps, app)
	}

	logging.FromContext(ctx).Info("found unique apps from transactions", zap.Int("count", len(apps)))
	return apps, nil
}

// FetchTransactions retrieves transactions from the Shopify Partner API for a given app
// within the specified date range. Handles pagination automatically.
func (c *ShopifyPartnerClient) FetchTransactions(
	ctx context.Context,
	accessToken string,
	appID uuid.UUID,
	from, to time.Time,
) ([]*entity.Transaction, error) {
	// Get organization ID from the client context or use a default
	// In production, this would come from the partner account
	organizationID := c.getOrganizationID(ctx)
	if organizationID == "" {
		return nil, fmt.Errorf("organization ID not set")
	}

	var allTransactions []*entity.Transaction
	var cursor string
	hasNextPage := true

	for hasNextPage {
		transactions, nextCursor, more, err := c.fetchTransactionPage(
			ctx, organizationID, accessToken, appID, from, to, cursor,
		)
		if err != nil {
			return nil, err
		}

		allTransactions = append(allTransactions, transactions...)
		cursor = nextCursor
		hasNextPage = more

		logging.FromContext(ctx).Info("fetched transactions page",
			zap.Int("count", len(transactions)),
			zap.Int("total", len(allTransactions)),
			zap.Bool("has_more", hasNextPage))
	}

	logging.FromContext(ctx).Info("total transactions fetched",
		zap.Int("count", len(allTransactions)),
		zap.String("app_id", appID.String()))
	return allTransactions, nil
}

// fetchTransactionPage fetches a single page of transactions
func (c *ShopifyPartnerClient) fetchTransactionPage(
	ctx context.Context,
	organizationID, accessToken string,
	appID uuid.UUID,
	from, to time.Time,
	cursor string,
) ([]*entity.Transaction, string, bool, error) {
	// Build the GraphQL query with pagination and date filtering
	// Includes all required fields per Shopify Partner API documentation
	query := `
		query($first: Int!, $after: String, $createdAtMin: DateTime!, $createdAtMax: DateTime!) {
			transactions(first: $first, after: $after, createdAtMin: $createdAtMin, createdAtMax: $createdAtMax) {
				edges {
					cursor
					node {
						__typename
						id
						createdAt
						... on AppSubscriptionSale {
							chargeId
							billingInterval
							app { id name }
							shop {
								id
								myshopifyDomain
								name
							}
							grossAmount { amount currencyCode }
							netAmount { amount currencyCode }
							shopifyFee { amount currencyCode }
						}
						... on AppUsageSale {
							chargeId
							app { id name }
							shop {
								id
								myshopifyDomain
								name
							}
							grossAmount { amount currencyCode }
							netAmount { amount currencyCode }
							shopifyFee { amount currencyCode }
						}
						... on AppOneTimeSale {
							chargeId
							app { id name }
							shop {
								id
								myshopifyDomain
								name
							}
							grossAmount { amount currencyCode }
							netAmount { amount currencyCode }
							shopifyFee { amount currencyCode }
						}
						... on AppSaleAdjustment {
							chargeId
							app { id name }
							shop {
								id
								myshopifyDomain
								name
							}
							grossAmount { amount currencyCode }
							netAmount { amount currencyCode }
							shopifyFee { amount currencyCode }
						}
						... on AppSaleCredit {
							chargeId
							app { id name }
							shop {
								id
								myshopifyDomain
								name
							}
							grossAmount { amount currencyCode }
							netAmount { amount currencyCode }
							shopifyFee { amount currencyCode }
						}
					}
				}
				pageInfo {
					hasNextPage
				}
			}
		}
	`

	variables := map[string]interface{}{
		"first":        100,
		"createdAtMin": from.Format(time.RFC3339),
		"createdAtMax": to.Format(time.RFC3339),
	}
	if cursor != "" {
		variables["after"] = cursor
	}
	// The Partner API's `transactions` field takes NO app argument, so this
	// request returns the ORGANIZATION'S ENTIRE transaction stream. There is no
	// server-side per-app filter to ask for; filtering happens below, on the
	// `app { id }` each node carries.
	//
	// A variable named appId used to be set here under the comment "Pass app
	// GID so the API returns only this app's transactions". The query declares
	// only ($first, $after, $createdAtMin, $createdAtMax) and the string appId
	// appears nowhere in it, so the variable was accepted and ignored — every
	// node in the org's stream was then stamped with the CALLER's appID,
	// putting one app's revenue in another app's ledger (F94/F82).
	appGID := c.getPartnerAppGID(ctx)
	if appGID == "" {
		// Fail closed. Without the GID there is no way to tell this app's
		// transactions from the rest of the organization's, and the failure
		// mode is silent mis-attribution rather than an error. Both production
		// callers set it (sync_service and transaction_processor).
		return nil, "", false, fmt.Errorf("partner app GID missing from context: cannot attribute transactions to app %s", appID)
	}

	url := fmt.Sprintf("%s/%s/api/%s/graphql.json", c.baseURL, organizationID, partnerAPIVersion)

	reqBody, err := json.Marshal(map[string]interface{}{
		"query":     query,
		"variables": variables,
	})
	if err != nil {
		return nil, "", false, fmt.Errorf("failed to marshal query: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, "", false, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Shopify-Access-Token", accessToken)

	// Use rate-limited execution with retry
	resp, body, err := c.executeWithRetry(ctx, req)
	if err != nil {
		return nil, "", false, fmt.Errorf("failed to execute request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, "", false, fmt.Errorf("unexpected status code %d: %s", resp.StatusCode, string(body))
	}

	// Parse response
	var result transactionsResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, "", false, fmt.Errorf("failed to decode response: %w", err)
	}

	if len(result.Errors) > 0 {
		return nil, "", false, fmt.Errorf("graphql error: %s", result.Errors[0].Message)
	}

	// Convert to domain entities
	var transactions []*entity.Transaction
	var lastCursor string

	foreign := 0
	for _, edge := range result.Data.Transactions.Edges {
		lastCursor = edge.Cursor
		tx := c.parseTransaction(edge.Node, appID)
		if tx == nil {
			// Dropped because the node carries no app — which, for a
			// __typename the query requests no fragment for, means Shopify has
			// added a revenue type we do not model. The money is real and it is
			// NOT in the ledger, so totals understate with nothing to explain
			// the gap. Say so (F76).
			if !knownTransactionTypes[edge.Node.Typename] {
				logging.FromContext(ctx).Warn("dropped a transaction of an unmodelled type — revenue is missing from the ledger until a fragment and a charge-type mapping are added for it",
					zap.String("typename", edge.Node.Typename),
					zap.String("transaction_gid", edge.Node.ID))
			}
			continue
		}
		// The response is the whole organization's stream (see the query
		// above), and parseTransaction has just stamped this node with the
		// CALLER's appID. Keep only the nodes whose own app GID matches the app
		// being synced, or another app's revenue lands in this app's ledger.
		//
		// entity.FilterTransactionsByApp documents exactly this and had zero
		// callers tree-wide — the hazard was written down and the guard against
		// it was dead code (F94/F82).
		if tx.PartnerAppGID != appGID {
			foreign++
			continue
		}
		transactions = append(transactions, tx)
	}

	if foreign > 0 {
		logging.FromContext(ctx).Debug("dropped transactions belonging to other apps in this organization",
			zap.Int("dropped", foreign),
			zap.Int("kept", len(transactions)),
			zap.String("app_gid", appGID))
	}

	return transactions, lastCursor, result.Data.Transactions.PageInfo.HasNextPage, nil
}

// transactionsResponse represents the GraphQL response structure
type transactionsResponse struct {
	Data struct {
		Transactions struct {
			Edges []struct {
				Cursor string          `json:"cursor"`
				Node   transactionNode `json:"node"`
			} `json:"edges"`
			PageInfo struct {
				HasNextPage bool `json:"hasNextPage"`
			} `json:"pageInfo"`
		} `json:"transactions"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// transactionNode represents a transaction from the Partner API
type transactionNode struct {
	Typename  string `json:"__typename"`
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	ChargeID  string `json:"chargeId,omitempty"`
	// BillingInterval is AppPricingInterval on AppSubscriptionSale: ANNUAL or
	// EVERY_30_DAYS (the complete enum). Shopify tells us this directly; before
	// F132 the query did not ask for it and the ledger rebuild inferred it from
	// the gap between charges, defaulting a single-charge store to MONTHLY — so
	// an annual store's MRR read 12x too high.
	BillingInterval string `json:"billingInterval,omitempty"`
	App             *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"app,omitempty"`
	Shop *struct {
		ID              string `json:"id"`
		MyshopifyDomain string `json:"myshopifyDomain"`
		Name            string `json:"name"`
	} `json:"shop,omitempty"`
	GrossAmount *struct {
		Amount       string `json:"amount"`
		CurrencyCode string `json:"currencyCode"`
	} `json:"grossAmount,omitempty"`
	NetAmount *struct {
		Amount       string `json:"amount"`
		CurrencyCode string `json:"currencyCode"`
	} `json:"netAmount,omitempty"`
	// ShopifyFee is the amount Shopify retained (the revenue-share cut). Exposed by
	// all four sale types; drives the Profit & Expense report + Fee Guard.
	ShopifyFee *struct {
		Amount       string `json:"amount"`
		CurrencyCode string `json:"currencyCode"`
	} `json:"shopifyFee,omitempty"`
}

// parseTransaction converts a Partner API transaction to a domain entity
func (c *ShopifyPartnerClient) parseTransaction(node transactionNode, appID uuid.UUID) *entity.Transaction {
	if node.App == nil {
		return nil
	}
	// Shop can be nil for ReferralTransaction
	shopDomain := ""
	shopName := ""
	shopGID := ""
	if node.Shop != nil {
		shopDomain = node.Shop.MyshopifyDomain
		shopName = node.Shop.Name
		shopGID = node.Shop.ID
	}

	// Determine charge type based on transaction type (inferred from fields present)
	chargeType := c.inferChargeType(node)

	// Get both amounts - gross (subscription price) and net (revenue)
	grossCents, netCents, currency := c.parseAmounts(node)

	// Parse transaction date
	transactionDate, err := time.Parse(time.RFC3339, node.CreatedAt)
	if err != nil {
		zap.L().Warn("failed to parse transaction date",
			zap.String("created_at", node.CreatedAt),
			zap.Error(err))
		transactionDate = time.Now()
	}

	tx := entity.NewTransaction(
		appID,
		node.ID,
		shopDomain,
		shopName,
		chargeType,
		grossCents,
		netCents,
		currency,
		transactionDate,
	)

	// Shopify's retained fee (revenue-share cut) — populates the Profit & Expense
	// report and enables the Fee Guard (actual vs expected per revenue-share tier).
	if node.ShopifyFee != nil {
		tx.ShopifyFeeCents = parseAmountOrWarn(node.ShopifyFee.Amount, "shopifyFee", node.ID)
	}

	// Shopify's netAmount has a payment-processing deduction baked in that the Partner
	// API does NOT expose as its own field: grossAmount "excludes taxes" and shopifyFee
	// is only the revenue-share cut, yet net < gross − shopifyFee for real sales. We
	// recover the remainder so gross = net + shopifyFee + processing holds and the ledger
	// reconciles (see Ledger Reconciliation report). It is DERIVED, not independently
	// reported by Shopify — a per-month rate far from the norm signals missing shopifyFee
	// data rather than a real processing charge. Only positive-gross sales carry it;
	// refund/credit/adjustment nodes are the signed payout effect as-is (no processing).
	if chargeType != valueobject.ChargeTypeRefund && grossCents > 0 {
		if remainder := grossCents - tx.ShopifyFeeCents - netCents; remainder > 0 {
			tx.ProcessingFeeCents = remainder
		}
	}

	// Add shop details and source app GID for per-app filtering
	tx.ShopifyShopGID = shopGID
	tx.PartnerAppGID = node.App.ID

	// chargeId for AppSubscriptionSale is the subscription GID (gid://shopify/AppSubscription/...)
	if node.ChargeID != "" {
		tx.SubscriptionGID = node.ChargeID
	}

	// Carried through verbatim. The rebuild maps ANNUAL and EVERY_30_DAYS itself
	// and prefers this over detectBillingInterval, which only has to guess when
	// Shopify sends nothing — e.g. a usage or one-time charge, which has no
	// interval (F132).
	tx.BillingInterval = node.BillingInterval

	return tx
}

// inferChargeType determines the charge type based on GraphQL __typename
func (c *ShopifyPartnerClient) inferChargeType(node transactionNode) valueobject.ChargeType {
	switch node.Typename {
	case "AppSubscriptionSale":
		return valueobject.ChargeTypeRecurring
	case "AppUsageSale":
		return valueobject.ChargeTypeUsage
	case "AppOneTimeSale":
		return valueobject.ChargeTypeOneTime
	case "AppSaleAdjustment", "AppSaleCredit":
		// Refund/downgrade/chargeback (AppSaleAdjustment) or credit (AppSaleCredit) of an app
		// charge. Its netAmount is NEGATIVE (deducted from payout) and is stored as-is — the
		// truthful signed effect on the payout, so any SUM(net) nets it out. Consumers that
		// display refunds as a positive magnitude negate locally (see revenue_mix /
		// metrics_engine / earnings resolver). Both fragments are fetched above.
		return valueobject.ChargeTypeRefund
	default:
		// NOT recurring. RECURRING is the one answer that corrupts MRR, which
		// CLAUDE.md §7 requires to be recurring charges only, and an
		// unmodelled type is precisely the case with no evidence for it.
		// ONE_TIME keeps the money in total revenue — it was really received —
		// while keeping it out of the recurring figure.
		//
		// This branch is unreachable for a type Shopify adds on its own:
		// `app` is selected only inside the five fragments the query requests,
		// so an unrequested type arrives with no app and parseTransaction drops
		// it first (see fetchTransactionPage, which logs that). It becomes
		// reachable the moment someone adds a fragment and forgets to add the
		// case here, which is how F76 would become real.
		return valueobject.ChargeTypeOneTime
	}
}

// knownTransactionTypes are the __typename values the query requests
// fragments for. Anything else arrives with no app and no amounts.
var knownTransactionTypes = map[string]bool{
	"AppSubscriptionSale": true,
	"AppUsageSale":        true,
	"AppOneTimeSale":      true,
	"AppSaleAdjustment":   true,
	"AppSaleCredit":       true,
}

// parseAmounts extracts both gross and net amounts in cents and currency from the transaction
// - grossAmount: Subscription price (what customer pays)
// - netAmount: Revenue (what you receive after Shopify's cut)
func (c *ShopifyPartnerClient) parseAmounts(node transactionNode) (grossCents, netCents int64, currency string) {
	// "" means "nothing has told us a currency", because no partner is paid in
	// the empty string.
	//
	// This was "USD", which is simultaneously a real currency — so the check
	// below could not tell "unset" from "genuinely USD", and a transaction
	// whose gross really was USD had its currency overwritten by the net's.
	// A transaction carrying no amounts at all (reachable: see the comment
	// above about nodes arriving with no app and no amounts) was stored as USD
	// out of nothing.
	//
	// It also made the question unanswerable. CurrencyBreakdown exists to
	// measure whether this product has multi-currency data, and that answer
	// gates per-currency aggregation (F27). With USD standing in for unknown,
	// the measurement could only ever report one currency and would have been
	// cited as "no problem found" when the truth was "I cannot see".
	//
	// The rule: never use a valid value as the marker for a missing one. Same
	// shape as AUDIT_RETENTION_DAYS=0 meaning keep-forever.
	currency = ""

	if node.GrossAmount != nil {
		grossCents = parseAmountOrWarn(node.GrossAmount.Amount, "grossAmount", node.ID)
		// Gross is what the merchant was charged, in the charge's own currency.
		// It wins where present.
		currency = node.GrossAmount.CurrencyCode
	}

	if node.NetAmount != nil {
		netCents = parseAmountOrWarn(node.NetAmount.Amount, "netAmount", node.ID)
		if currency == "" && node.NetAmount.CurrencyCode != "" {
			currency = node.NetAmount.CurrencyCode
		}
	}

	if currency == "" {
		// Not fatal: the amounts are still usable and the ledger still rebuilds.
		// But a money row with no unit cannot be converted or safely totalled,
		// so it must be visible rather than quietly defaulted.
		zap.L().Warn("transaction carries no currency on any amount",
			zap.String("node_id", node.ID),
			zap.String("stored_as", ""))
	}

	return grossCents, netCents, currency
}

// getOrganizationID retrieves the organization ID from context
// This should be set when creating requests
func (c *ShopifyPartnerClient) getOrganizationID(ctx context.Context) string {
	if orgID, ok := ctx.Value(organizationIDKey).(string); ok {
		return orgID
	}
	return ""
}

// organizationIDKey is the context key for organization ID
type contextKey string

const organizationIDKey contextKey = "organizationID"
const partnerAppGIDKey contextKey = "partnerAppGID"

// WithOrganizationID returns a new context with the organization ID set
func WithOrganizationID(ctx context.Context, orgID string) context.Context {
	return context.WithValue(ctx, organizationIDKey, orgID)
}

// WithPartnerAppGID returns a new context with the partner app GID set
// (e.g. "gid://partners/App/2001") so the API query can filter by app
func WithPartnerAppGID(ctx context.Context, gid string) context.Context {
	return context.WithValue(ctx, partnerAppGIDKey, gid)
}

// getPartnerAppGID retrieves the partner app GID from context
func (c *ShopifyPartnerClient) getPartnerAppGID(ctx context.Context) string {
	if gid, ok := ctx.Value(partnerAppGIDKey).(string); ok {
		return gid
	}
	return ""
}

// AppEvent represents an app lifecycle event from the Partner API
type AppEvent struct {
	Type       string // one of Partner API AppEventTypes, e.g. RELATIONSHIP_INSTALLED/REACTIVATED/UNINSTALLED/DEACTIVATED, SUBSCRIPTION_CHARGE_ACTIVATED/ACCEPTED/CANCELED/EXPIRED/FROZEN/UNFROZEN/DECLINED (see GetLatestSubscriptionStatus)
	ShopID     string
	ShopName   string
	OccurredAt time.Time
}

// FetchAppEvents retrieves lifecycle events for an app, optionally filtered by shop.
// Events span the full Partner API AppEventTypes enum (relationship + subscription-charge
// lifecycle); GetLatestSubscriptionStatus interprets the status-relevant ones.
func (c *ShopifyPartnerClient) FetchAppEvents(
	ctx context.Context,
	organizationID, accessToken string,
	appGID string,
	shopGID string, // Optional: filter by shop
) ([]AppEvent, error) {
	// App.events has no sortKey/reverse (verified against Partner API 2026-04), and the
	// Partner API rejects `last` without a `before` cursor ("Using last without before is
	// not supported"). So forward-paginate with first/after and collect EVERY event for the
	// shop — completeness matters (installs, subscription-charge accepts, and the most
	// recent status-deciding events for busy shops). GetLatestSubscriptionStatus sorts by
	// OccurredAt desc, so page order doesn't matter.
	// The Partner API's PageInfo has NO endCursor (unlike Admin/Storefront) — the next
	// cursor is the LAST edge's `cursor`, and pageInfo only exposes hasNextPage. (Same
	// pattern as FetchTransactions.)
	const query = `
		query($appId: ID!, $shopId: ID, $cursor: String) {
			app(id: $appId) {
				events(shopId: $shopId, first: 100, after: $cursor) {
					edges {
						cursor
						node {
							type
							occurredAt
							shop {
								id
								name
							}
						}
					}
					pageInfo {
						hasNextPage
					}
				}
			}
		}
	`

	url := fmt.Sprintf("%s/%s/api/%s/graphql.json", c.baseURL, organizationID, partnerAPIVersion)

	var events []AppEvent
	cursor := ""
	// Safety bound. This is called BOTH per-shop and APP-WIDE (empty shopId → every
	// shop's full lifecycle stream), so the app-wide path can be large; 20000 pages ×
	// 100 = 2M events. If the bound is hit while the API still reports more pages we
	// return an error rather than silently truncating — a partial stream would yield a
	// wrong install count with no signal.
	const maxPages = 20000
	truncated := false
	for page := 0; page < maxPages; page++ {
		variables := map[string]interface{}{
			"appId": appGID,
		}
		if shopGID != "" {
			variables["shopId"] = shopGID
		}
		if cursor != "" {
			variables["cursor"] = cursor
		}

		reqBody, err := json.Marshal(map[string]interface{}{
			"query":     query,
			"variables": variables,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to marshal query: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
		if err != nil {
			return nil, fmt.Errorf("failed to create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Shopify-Access-Token", accessToken)

		resp, body, err := c.executeWithRetry(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("failed to execute request: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("unexpected status code %d: %s", resp.StatusCode, string(body))
		}

		var result struct {
			Data struct {
				App struct {
					Events struct {
						Edges []struct {
							Cursor string `json:"cursor"`
							Node   struct {
								Type       string `json:"type"`
								OccurredAt string `json:"occurredAt"`
								Shop       *struct {
									ID   string `json:"id"`
									Name string `json:"name"`
								} `json:"shop"`
							} `json:"node"`
						} `json:"edges"`
						PageInfo struct {
							HasNextPage bool `json:"hasNextPage"`
						} `json:"pageInfo"`
					} `json:"events"`
				} `json:"app"`
			} `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}

		if err := json.Unmarshal(body, &result); err != nil {
			return nil, fmt.Errorf("failed to decode response: %w", err)
		}
		if len(result.Errors) > 0 {
			return nil, fmt.Errorf("graphql error: %s", result.Errors[0].Message)
		}

		edges := result.Data.App.Events.Edges
		lastCursor := ""
		for _, edge := range edges {
			lastCursor = edge.Cursor
			event := AppEvent{Type: edge.Node.Type}
			if edge.Node.OccurredAt != "" {
				if t, err := time.Parse(time.RFC3339, edge.Node.OccurredAt); err == nil {
					event.OccurredAt = t
				}
			}
			if edge.Node.Shop != nil {
				event.ShopID = edge.Node.Shop.ID
				event.ShopName = edge.Node.Shop.Name
			}
			events = append(events, event)
		}

		// App-wide fetch can span thousands of pages — heartbeat so the long call
		// isn't silent. Only for the app-wide path (shopGID == "") to avoid spamming
		// the per-shop status_sync calls.
		if shopGID == "" && (page+1)%50 == 0 {
			logging.FromContext(ctx).Info("app-wide events progress",
				zap.Int("count", len(events)),
				zap.Int("page", page+1),
				zap.String("partner_app_gid", appGID))
		}

		// Next cursor is the last edge's cursor (Partner API has no pageInfo.endCursor).
		if !result.Data.App.Events.PageInfo.HasNextPage || lastCursor == "" {
			break
		}
		cursor = lastCursor
		if page == maxPages-1 {
			truncated = true // hit the bound with more pages still available
		}
	}

	if truncated {
		return nil, fmt.Errorf("app events exceeded %d-page safety bound for app %s; refusing to compute from a truncated stream", maxPages, appGID)
	}
	return events, nil
}

// LifecycleCounts is the current app-wide install-lifecycle snapshot derived from
// the RELATIONSHIP_* event stream (all values are distinct-shop counts):
//   - Active        = shops whose LATEST relationship event is INSTALLED or
//     REACTIVATED (currently installed; = Shopify "active installs" / Mantle
//     "active users").
//   - EverInstalled = shops that ever had an INSTALLED event (lifetime install
//     base; = Mantle "Installed").
//   - Uninstalled   = shops whose latest relationship event is UNINSTALLED.
//   - Deactivated   = shops whose latest relationship event is DEACTIVATED.
//   - Reactivated   = shops that ever had a REACTIVATED event (returning users).
type LifecycleCounts struct {
	Active        int
	EverInstalled int
	Uninstalled   int
	Deactivated   int
	Reactivated   int
}

// CountLifecycle runs a per-shop state machine over the app-wide RELATIONSHIP
// event stream. Shops are keyed by ShopID (GID), falling back to ShopName;
// non-relationship events (subscription charges etc.) are ignored.
func CountLifecycle(events []AppEvent) LifecycleCounts {
	type shopState struct {
		latest     time.Time
		seen       bool
		active     bool
		latestKind string
		everInst   bool
		everReact  bool
	}
	byShop := make(map[string]*shopState)
	for _, ev := range events {
		var isRel, isActive bool
		switch ev.Type {
		case "RELATIONSHIP_INSTALLED", "RELATIONSHIP_REACTIVATED":
			isRel, isActive = true, true
		case "RELATIONSHIP_UNINSTALLED", "RELATIONSHIP_DEACTIVATED":
			isRel = true // inactive
		}
		if !isRel {
			continue
		}
		key := ev.ShopID
		if key == "" {
			key = ev.ShopName
		}
		if key == "" {
			continue
		}
		s := byShop[key]
		if s == nil {
			s = &shopState{}
			byShop[key] = s
		}
		switch ev.Type {
		case "RELATIONSHIP_INSTALLED":
			s.everInst = true
		case "RELATIONSHIP_REACTIVATED":
			s.everReact = true
		}
		// Latest event by OccurredAt wins; at an EQUAL timestamp an active signal
		// outranks an inactive one (deterministic tie-break, mirroring the
		// cancel-trap preference in statusEventPriority) so the count is stable
		// across resyncs regardless of API/slice order.
		if !s.seen || ev.OccurredAt.After(s.latest) ||
			(ev.OccurredAt.Equal(s.latest) && isActive && !s.active) {
			s.latest = ev.OccurredAt
			s.active = isActive
			s.latestKind = ev.Type
			s.seen = true
		}
	}
	var lc LifecycleCounts
	for _, s := range byShop {
		if s.everInst {
			lc.EverInstalled++
		}
		if s.everReact {
			lc.Reactivated++
		}
		switch s.latestKind {
		case "RELATIONSHIP_INSTALLED", "RELATIONSHIP_REACTIVATED":
			lc.Active++
		case "RELATIONSHIP_UNINSTALLED":
			lc.Uninstalled++
		case "RELATIONSHIP_DEACTIVATED":
			lc.Deactivated++
		}
	}
	return lc
}

// CountInstalls returns the active and lifetime install counts. Thin wrapper over
// CountLifecycle, preserved for existing callers (event_processor install-count).
func CountInstalls(events []AppEvent) (active, total int) {
	lc := CountLifecycle(events)
	return lc.Active, lc.EverInstalled
}

// GetLatestSubscriptionStatus determines subscription status from the latest
// (by OccurredAt) status-relevant app event.
// Returns: "ACTIVE", "FROZEN", "CANCELLED", "UNINSTALLED", "PENDING", or "" if unknown.
func GetLatestSubscriptionStatus(events []AppEvent) string {
	status, _ := GetLatestSubscriptionStatusWithTime(events)
	return status
}

// GetLatestSubscriptionStatusWithTime is GetLatestSubscriptionStatus plus the
// OccurredAt of the deciding event, so callers can reconcile a terminal status
// against billing reality (a recurring charge dated AFTER a CANCELLED/UNINSTALLED
// event means that event was a stale/plan-change cancel, not real churn).
func GetLatestSubscriptionStatusWithTime(events []AppEvent) (string, time.Time) {
	if len(events) == 0 {
		return "", time.Time{}
	}

	// Decide status from the LATEST event by OccurredAt — never trust the
	// slice/API order (it isn't guaranteed sorted). Tie-break: an accepted
	// charge outranks a cancel at the same timestamp so an upgrade/downgrade
	// (Shopify cancels the old subscription and accepts a new one, often at the
	// same instant) is not misread as churn — the "cancel trap".
	sorted := make([]AppEvent, len(events))
	copy(sorted, events)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].OccurredAt.Equal(sorted[j].OccurredAt) {
			return sorted[i].OccurredAt.After(sorted[j].OccurredAt)
		}
		return statusEventPriority(sorted[i].Type) > statusEventPriority(sorted[j].Type)
	})

	for _, event := range sorted {
		switch event.Type {
		case "RELATIONSHIP_UNINSTALLED", "RELATIONSHIP_DEACTIVATED":
			// Uninstalled, or the relationship was deactivated (store closed/frozen
			// by Shopify) — terminal churn.
			return "UNINSTALLED", event.OccurredAt
		case "SUBSCRIPTION_CHARGE_CANCELED", "SUBSCRIPTION_CHARGE_EXPIRED":
			// Cancelled, or the charge expired (approval window lapsed / not renewed).
			return "CANCELLED", event.OccurredAt
		case "SUBSCRIPTION_CHARGE_FROZEN", "SUBSCRIPTION_CHARGE_DECLINED":
			// Frozen, or a payment was declined — a recoverable payment issue, not
			// terminal churn.
			return "FROZEN", event.OccurredAt
		case "SUBSCRIPTION_CHARGE_ACTIVATED", "SUBSCRIPTION_CHARGE_UNFROZEN", "SUBSCRIPTION_CHARGE_ACCEPTED":
			// Activated = a recurring charge went live (the event monthly renewals
			// emit — NOT ACCEPTED, which only fires at initial approval); unfrozen
			// restores billing; accepted (re)starts it — all ACTIVE.
			return "ACTIVE", event.OccurredAt
		case "RELATIONSHIP_INSTALLED", "RELATIONSHIP_REACTIVATED":
			// Installed or reinstalled (reactivated) but no subscription-charge event
			// yet — trial or pending. A later charge event, if any, outranks this.
			return "PENDING", event.OccurredAt
		}
	}

	return "", time.Time{}
}

// statusEventPriority ranks status-relevant events for same-timestamp tie-breaks.
// Higher wins. Active signals (accepted / unfrozen) outrank a cancel so a
// same-instant upgrade/downgrade (Shopify cancels the old sub and accepts a new
// one) reads as ACTIVE, not churn.
func statusEventPriority(eventType string) int {
	switch eventType {
	case "SUBSCRIPTION_CHARGE_ACTIVATED":
		return 7 // recurring charge live — strongest active signal
	case "SUBSCRIPTION_CHARGE_ACCEPTED":
		return 6
	case "SUBSCRIPTION_CHARGE_UNFROZEN":
		return 5
	case "RELATIONSHIP_REACTIVATED":
		return 4
	case "RELATIONSHIP_INSTALLED":
		return 3
	case "SUBSCRIPTION_CHARGE_FROZEN", "SUBSCRIPTION_CHARGE_DECLINED":
		return 2
	case "SUBSCRIPTION_CHARGE_CANCELED", "SUBSCRIPTION_CHARGE_EXPIRED":
		return 1
	case "RELATIONSHIP_UNINSTALLED", "RELATIONSHIP_DEACTIVATED":
		return 0
	default:
		return -1
	}
}

// FetchInstallCount retrieves the number of shops that have installed the app
// by counting RELATIONSHIP_INSTALLED events with pagination
func (c *ShopifyPartnerClient) FetchInstallCount(
	ctx context.Context,
	organizationID, accessToken, partnerAppID string,
) (int, error) {
	// Use a set to track unique shop IDs
	installedShops := make(map[string]bool)
	uninstalledShops := make(map[string]bool)
	var cursor string
	hasNextPage := true

	for hasNextPage {
		count, installs, uninstalls, nextCursor, more, err := c.fetchInstallEventPage(
			ctx, organizationID, accessToken, partnerAppID, cursor,
		)
		if err != nil {
			return 0, err
		}

		// Track installed shops
		for _, shopID := range installs {
			installedShops[shopID] = true
		}

		// Track uninstalled shops
		for _, shopID := range uninstalls {
			uninstalledShops[shopID] = true
		}

		cursor = nextCursor
		hasNextPage = more

		logging.FromContext(ctx).Info("fetched install events page",
			zap.Int("count", count),
			zap.Int("installs", len(installedShops)),
			zap.Int("uninstalls", len(uninstalledShops)),
			zap.Bool("has_more", hasNextPage))
	}

	// Calculate current installs = installed - uninstalled
	currentInstalls := 0
	for shopID := range installedShops {
		if !uninstalledShops[shopID] {
			currentInstalls++
		}
	}

	logging.FromContext(ctx).Info("total current installs",
		zap.Int("current_installs", currentInstalls),
		zap.Int("installed", len(installedShops)),
		zap.Int("uninstalled", len(uninstalledShops)))

	return currentInstalls, nil
}

// fetchInstallEventPage fetches a single page of install/uninstall events
func (c *ShopifyPartnerClient) fetchInstallEventPage(
	ctx context.Context,
	organizationID, accessToken, partnerAppID, cursor string,
) (int, []string, []string, string, bool, error) {
	// Query for both RELATIONSHIP_INSTALLED and RELATIONSHIP_UNINSTALLED events
	query := `
		query($appId: ID!, $first: Int!, $after: String) {
			app(id: $appId) {
				events(
					first: $first
					after: $after
					types: [RELATIONSHIP_INSTALLED, RELATIONSHIP_UNINSTALLED]
				) {
					edges {
						cursor
						node {
							type
							shop {
								id
							}
						}
					}
					pageInfo {
						hasNextPage
					}
				}
			}
		}
	`

	variables := map[string]interface{}{
		"appId": partnerAppID,
		"first": 100,
	}
	if cursor != "" {
		variables["after"] = cursor
	}

	url := fmt.Sprintf("%s/%s/api/%s/graphql.json", c.baseURL, organizationID, partnerAPIVersion)

	reqBody, err := json.Marshal(map[string]interface{}{
		"query":     query,
		"variables": variables,
	})
	if err != nil {
		return 0, nil, nil, "", false, fmt.Errorf("failed to marshal query: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return 0, nil, nil, "", false, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Shopify-Access-Token", accessToken)

	resp, body, err := c.executeWithRetry(ctx, req)
	if err != nil {
		return 0, nil, nil, "", false, fmt.Errorf("failed to execute request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return 0, nil, nil, "", false, fmt.Errorf("unexpected status code %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Data struct {
			App struct {
				Events struct {
					Edges []struct {
						Cursor string `json:"cursor"`
						Node   struct {
							Type string `json:"type"`
							Shop *struct {
								ID string `json:"id"`
							} `json:"shop"`
						} `json:"node"`
					} `json:"edges"`
					PageInfo struct {
						HasNextPage bool `json:"hasNextPage"`
					} `json:"pageInfo"`
				} `json:"events"`
			} `json:"app"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return 0, nil, nil, "", false, fmt.Errorf("failed to decode response: %w", err)
	}

	if len(result.Errors) > 0 {
		return 0, nil, nil, "", false, fmt.Errorf("graphql error: %s", result.Errors[0].Message)
	}

	var installs, uninstalls []string
	var lastCursor string

	for _, edge := range result.Data.App.Events.Edges {
		lastCursor = edge.Cursor
		if edge.Node.Shop == nil {
			continue
		}

		switch edge.Node.Type {
		case "RELATIONSHIP_INSTALLED":
			installs = append(installs, edge.Node.Shop.ID)
		case "RELATIONSHIP_UNINSTALLED":
			uninstalls = append(uninstalls, edge.Node.Shop.ID)
		}
	}

	return len(result.Data.App.Events.Edges), installs, uninstalls, lastCursor, result.Data.App.Events.PageInfo.HasNextPage, nil
}
