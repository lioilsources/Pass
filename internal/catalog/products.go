package catalog

import (
	"fmt"
	"regexp"
	"strings"
)

// Product kinds.
const (
	// KindSingle unlocks one item (a skin, a deck, a collection). Only these
	// add up to unlock_value_usd.
	KindSingle = "single"
	// KindAllBundle is one tier of an app's complete-the-set "everything"
	// bundle. It is credited at the price of the tier bought but never counted
	// in unlock_value_usd, since it unlocks the same items again.
	KindAllBundle = "all_bundle"
)

// Product is one non-consumable an app sells itself (not the Pass). Credit
// towards a cheaper Pass tier is the sum of PriceUSD over owned products.
type Product struct {
	IOS      string  `json:"ios"`
	Android  string  `json:"android"`
	PriceUSD float64 `json:"price_usd"`
	Kind     string  `json:"kind"`
	// Approved says whether the App Store product is approved and on sale.
	// Absent means not known from the catalog; `passctl asc iaps` tells.
	Approved *bool `json:"approved,omitempty"`
	// Verified false marks a Play ID taken from the app's code and not yet
	// checked in Play Console. Absent means verified.
	Verified *bool `json:"verified,omitempty"`
}

// AndroidVerified reports whether the Play ID was checked in Play Console.
func (p Product) AndroidVerified() bool { return p.Verified == nil || *p.Verified }

// One string must be valid on both stores: Play rejects uppercase.
var productIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._]*$`)

// ValueRangeCents returns the bounds unlock_value_usd must fall in, from the
// single products: low counts those known to be approved, high every one not
// known to be unapproved. exact is true when every single's approval is known,
// so low == high and the value must match it.
func (a App) ValueRangeCents() (low, high int64, exact bool) {
	exact = true
	for _, p := range a.Products {
		if p.Kind != KindSingle {
			continue
		}
		c := Cents(p.PriceUSD)
		switch {
		case p.Approved == nil:
			high += c
			exact = false
		case *p.Approved:
			low += c
			high += c
		}
	}
	return low, high, exact
}

func (a App) validateProducts(where string, add func(string, ...any)) {
	if len(a.Products) == 0 {
		return
	}
	seen := map[string]bool{}
	for i, p := range a.Products {
		at := fmt.Sprintf("%s.products[%d]", where, i)
		for _, id := range []struct{ store, val string }{{"ios", p.IOS}, {"android", p.Android}} {
			switch {
			case !productIDRe.MatchString(id.val):
				add("%s: %s id %q must match %s", at, id.store, id.val, productIDRe)
			case strings.HasPrefix(id.val, iosProductPrefix) || strings.HasPrefix(id.val, AndroidLifetimeSKU) || strings.HasPrefix(id.val, AndroidYearlySKU):
				add("%s: %s id %q is a Pass product, not an app product", at, id.store, id.val)
			case seen[id.store+"/"+id.val]:
				add("%s: duplicate %s id %q", at, id.store, id.val)
			}
			seen[id.store+"/"+id.val] = true
		}
		if Cents(p.PriceUSD) <= 0 {
			add("%s: price_usd must be positive", at)
		}
		if p.Kind != KindSingle && p.Kind != KindAllBundle {
			add("%s: kind %q must be %q or %q", at, p.Kind, KindSingle, KindAllBundle)
		}
	}
	low, high, exact := a.ValueRangeCents()
	switch {
	case a.UnlockValueUSD == nil:
		if low > 0 {
			add("%s: unlock_value_usd is null but approved single products add up to %s", where, USD(low))
		}
	case exact && Cents(*a.UnlockValueUSD) != low:
		add("%s: unlock_value_usd %s must equal the sum of approved single products %s (all_bundle excluded)",
			where, USD(Cents(*a.UnlockValueUSD)), USD(low))
	case !exact && (Cents(*a.UnlockValueUSD) < low || Cents(*a.UnlockValueUSD) > high):
		add("%s: unlock_value_usd %s is outside %s–%s, the sum of single products (all_bundle excluded) by approval",
			where, USD(Cents(*a.UnlockValueUSD)), USD(low), USD(high))
	}
}
