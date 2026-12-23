package persistence

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

func whereOf(t *testing.T, filters repository.EventFilters) string {
	t.Helper()
	conditions, _, _ := eventFilterConditions(uuid.New(), filters)
	return strings.Join(conditions, " AND ")
}

// The Events store filter returned nothing for exactly the shops that pay you.
//
// app_events.shopify_shop_gid holds the shop's DOMAIN when it has a
// subscription, else its NAME, else the GID. The handler resolves a domain to
// shop GIDs via subscriptions — which succeeds only for shops that HAVE a
// subscription, i.e. precisely the ones stored under their domain.
//
// The two were an `else if`, so resolving any GID dropped the domain term and
// a charged shop's events never matched. The comment called ILIKE a "fallback
// … e.g. no subscriptions yet", which is backwards (F78).
func TestEventFilter_MatchesDomainAndGIDsTogether(t *testing.T) {
	where := whereOf(t, repository.EventFilters{
		StoreDomain: "paying-shop.myshopify.com",
		ShopGIDs:    []string{"gid://shopify/Shop/1"},
	})

	if !strings.Contains(where, "ILIKE") {
		t.Errorf("the domain term was dropped when GIDs resolved — this is the paying-shop case:\n%s", where)
	}
	if !strings.Contains(where, "IN (") {
		t.Errorf("the GID term is missing:\n%s", where)
	}
	if !strings.Contains(where, " OR ") {
		t.Errorf("the two shop terms are not an OR:\n%s", where)
	}
}

// Review Focus #1: a shop with a subscription but no ShopifyShopGID resolves
// no GIDs, so the domain term must still be present on its own.
func TestEventFilter_DomainOnlyStillMatches(t *testing.T) {
	where := whereOf(t, repository.EventFilters{StoreDomain: "shop.myshopify.com"})

	if !strings.Contains(where, "ILIKE") {
		t.Errorf("a domain with no resolved GIDs produced no shop term:\n%s", where)
	}
	if strings.Contains(where, " OR ") {
		t.Errorf("a single term should not be OR-joined:\n%s", where)
	}
}

func TestEventFilter_GIDsOnlyStillMatch(t *testing.T) {
	where := whereOf(t, repository.EventFilters{ShopGIDs: []string{"gid://shopify/Shop/1", "gid://shopify/Shop/2"}})

	if !strings.Contains(where, "IN (") {
		t.Errorf("GIDs alone produced no shop term:\n%s", where)
	}
	if strings.Contains(where, "ILIKE") {
		t.Errorf("an ILIKE appeared with no domain supplied:\n%s", where)
	}
}

// The other filters must keep working, and the shop terms must be bracketed —
// an unbracketed OR inside an AND chain changes the whole query's meaning.
func TestEventFilter_ShopTermsAreBracketed(t *testing.T) {
	where := whereOf(t, repository.EventFilters{
		EventType:   "RELATIONSHIP_INSTALLED",
		StoreDomain: "shop.myshopify.com",
		ShopGIDs:    []string{"gid://shopify/Shop/1"},
		Since:       time.Now().Add(-24 * time.Hour),
	})

	if !strings.Contains(where, "(shopify_shop_gid IN") {
		t.Errorf("the OR group is not bracketed, so it binds loosely against the other AND terms:\n%s", where)
	}
	for _, want := range []string{"app_id = $1", "event_type =", "occurred_at >="} {
		if !strings.Contains(where, want) {
			t.Errorf("lost the %q term:\n%s", want, where)
		}
	}
}

// Placeholder numbering must stay consecutive, or pgx binds the wrong args.
func TestEventFilter_PlaceholdersAreSequential(t *testing.T) {
	conditions, args, next := eventFilterConditions(uuid.New(), repository.EventFilters{
		EventType:   "X",
		StoreDomain: "d",
		ShopGIDs:    []string{"g1", "g2"},
		Since:       time.Now(),
	})
	where := strings.Join(conditions, " AND ")

	// app_id, event_type, two GIDs, domain, since.
	if len(args) != 6 {
		t.Fatalf("args = %d, want 6: %v", len(args), args)
	}
	for i := 1; i <= len(args); i++ {
		if !strings.Contains(where, "$"+strconv.Itoa(i)) {
			t.Errorf("placeholder $%d is missing:\n%s", i, where)
		}
	}
	if next != len(args)+1 {
		t.Errorf("next placeholder = %d, want %d", next, len(args)+1)
	}
}
