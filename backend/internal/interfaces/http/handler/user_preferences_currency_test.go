package handler

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// normalizeDisplayCurrency is a pure function, so this is a direct unit
// test -- no database needed, unlike most of UserPreferencesHandler.
func TestNormalizeDisplayCurrency(t *testing.T) {
	cases := map[string]string{
		"":     "",
		"USD":  "USD",
		"INR":  "INR",
		"EUR":  "", // the old (removed 2026-12-25) dropdown's leftovers
		"GBP":  "",
		"CAD":  "",
		"AUD":  "",
		"usd":  "", // case matters: this is an allow-list, not a case-fold
		"junk": "",
	}
	for in, want := range cases {
		if got := normalizeDisplayCurrency(in); got != want {
			t.Errorf("normalizeDisplayCurrency(%q) = %q, want %q", in, got, want)
		}
	}
}

// requestedDisplayCurrency must normalise too (fix round 2, C2): a caller
// asking for an unsupported currency gets treated as native, never passed
// to the rate lookup as if INR/USD were only two of many supported options.
func TestRequestedDisplayCurrencyRejectsUnsupportedValues(t *testing.T) {
	cases := map[string]string{
		"/x":                       "",
		"/x?display_currency=":     "",
		"/x?display_currency=USD":  "USD",
		"/x?display_currency=INR":  "INR",
		"/x?display_currency=EUR":  "",
		"/x?display_currency=GBP":  "",
		"/x?display_currency=junk": "",
	}
	for path, want := range cases {
		r := httptest.NewRequest("GET", path, nil)
		if got := requestedDisplayCurrency(r); got != want {
			t.Errorf("requestedDisplayCurrency(%q) = %q, want %q", path, got, want)
		}
	}
}

// Source-text guard for the two spots a real database is needed to exercise
// directly (this package has no pgxmock and UserPreferencesHandler.db is a
// concrete *pgxpool.Pool, not an interface) -- same technique as
// internal/infrastructure/persistence/fx_rate_repository_test.go's
// readRepoSource/funcBody, reimplemented locally since those are unexported
// to their own package.
//
// Pins fix round 2's C1: a user with no preferences row, or a row created by
// setSelectedOrg/setDefaultApp (neither of which writes currency, so the OLD
// column default fired), must read back as native ("") -- not "USD", which
// was indistinguishable from an actual choice and caused a fake "converted"
// label, a false 503 on mixed-currency apps, and a false 503 on apps with no
// subscriptions.
func TestGetSyncWorkspacePreferences_NoRowDefaultsToNativeCurrency(t *testing.T) {
	src := readHandlerSource(t, "user_preferences.go")
	body := funcBodyLocal(t, src, "GetSyncWorkspacePreferences")
	noRowBranch, _ := splitOnSecondOccurrence(t, body, `w.Header().Set("Content-Type", "application/json")`)

	if !strings.Contains(noRowBranch, `"currency":       ""`) &&
		!strings.Contains(noRowBranch, `"currency": ""`) {
		t.Error(`GetSyncWorkspacePreferences' no-row branch does not default "currency" to "" -- ` +
			"a user with no preferences row must read back as native, not a currency they never chose")
	}
	if strings.Contains(noRowBranch, `"USD"`) {
		t.Error(`GetSyncWorkspacePreferences' no-row branch still contains the literal "USD" -- ` +
			"it is a real currency, so it cannot also mean \"never set\"")
	}
}

// The found-row branch must normalise prefs.Currency before echoing it --
// otherwise a stored legacy value (the old USD/EUR/GBP/CAD/AUD dropdown's
// leftovers) is handed straight back as the live preference (fix round 2,
// C2's backend half; the Flutter half is settings_provider.dart).
func TestGetSyncWorkspacePreferences_FoundRowNormalisesCurrency(t *testing.T) {
	src := readHandlerSource(t, "user_preferences.go")
	body := funcBodyLocal(t, src, "GetSyncWorkspacePreferences")
	_, foundRowBranch := splitOnSecondOccurrence(t, body, `w.Header().Set("Content-Type", "application/json")`)

	if !strings.Contains(foundRowBranch, "normalizeDisplayCurrency(prefs.Currency)") {
		t.Error(`GetSyncWorkspacePreferences' found-row branch does not call ` +
			"normalizeDisplayCurrency(prefs.Currency) -- a legacy stored value outside " +
			"native/USD/INR would be echoed back as a live, honoured preference")
	}
}

// splitOnSecondOccurrence splits body at the START of the SECOND occurrence
// of marker -- GetSyncWorkspacePreferences has the shape
// "if err != nil { ...marker... } ...marker...", so the first marker sits
// inside the no-row branch and the second starts the found-row branch.
func splitOnSecondOccurrence(t *testing.T, body, marker string) (before, from string) {
	t.Helper()
	first := strings.Index(body, marker)
	if first < 0 {
		t.Fatalf("marker %q not found at all", marker)
	}
	rest := body[first+len(marker):]
	second := strings.Index(rest, marker)
	if second < 0 {
		t.Fatalf("marker %q only found once; expected it in both branches", marker)
	}
	splitAt := first + len(marker) + second
	return body[:splitAt], body[splitAt:]
}

func readHandlerSource(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

func funcBodyLocal(t *testing.T, src, funcName string) string {
	t.Helper()
	marker := ") " + funcName + "("
	i := strings.Index(src, marker)
	if i < 0 {
		t.Fatalf("function %s not found", funcName)
	}
	rest := src[i:]
	if j := strings.Index(rest, "\n}\n"); j >= 0 {
		rest = rest[:j]
	}
	return stripLineCommentsLocal(rest)
}

func stripLineCommentsLocal(src string) string {
	var out []string
	for _, line := range strings.Split(src, "\n") {
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
