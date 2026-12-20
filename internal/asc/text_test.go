package asc

import (
	"testing"
	"unicode/utf8"
)

// App Store Connect refuses a longer product description (409 TOO_LONG), and
// with it the price and the availability that follow.
func TestDescriptionsFitAppStore(t *testing.T) {
	const limit = 55
	for name, s := range map[string]string{"LifetimeDesc": LifetimeDesc, "YearlyDesc": YearlyDesc} {
		if n := utf8.RuneCountInString(s); n == 0 || n > limit {
			t.Errorf("%s has %d characters, the limit is %d", name, n, limit)
		}
	}
}
