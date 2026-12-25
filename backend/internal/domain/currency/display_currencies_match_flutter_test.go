package currency

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"testing"
)

// The Flutter Settings dropdown is the THIRD copy of the display-currency
// list, and it is the one a user actually picks from. Go cannot import it, so
// this reads it.
//
// Without this, C2's fix is only half done: the backend's two lists now derive
// from one definition, but Flutter could still offer a currency the scheduler
// holds no rates for, and the user would meet that as "Service temporarily
// unavailable. Retrying..." forever.
//
// It is deliberately a parse of the real file rather than a duplicated
// expectation -- a test that restates the list is a fourth copy.
func TestFlutterOffersExactlyTheSupportedDisplayCurrencies(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "frontend-flutter", "lib", "providers", "settings_provider.dart")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read the Flutter display-currency list at %s: %v\n"+
			"This guard exists because that file is a third copy of DisplayCurrencies. "+
			"If it moved, repoint this test -- do not delete it.", path, err)
	}

	block := regexp.MustCompile(`(?s)kDisplayCurrencyOptions\s*=\s*\{(.*?)\};`).FindSubmatch(src)
	if block == nil {
		t.Fatalf("kDisplayCurrencyOptions not found in %s; repoint this guard", path)
	}
	keys := regexp.MustCompile(`'([^']*)'\s*:`).FindAllSubmatch(block[1], -1)

	var offered []string
	sawNative := false
	for _, k := range keys {
		v := string(k[1])
		if v == "" {
			sawNative = true
			continue
		}
		offered = append(offered, v)
	}
	if !sawNative {
		t.Error(`the Flutter dropdown no longer offers '' (native); native is the default and must stay selectable`)
	}

	want := append([]string(nil), DisplayCurrencies...)
	sort.Strings(want)
	sort.Strings(offered)

	if len(want) != len(offered) {
		t.Fatalf("Flutter offers %v, backend supports %v -- the lists have diverged", offered, want)
	}
	for i := range want {
		if want[i] != offered[i] {
			t.Fatalf("Flutter offers %v, backend supports %v -- the lists have diverged", offered, want)
		}
	}
}
