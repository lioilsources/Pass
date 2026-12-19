package catalog

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Tier is one complete-the-set step of the lifetime Pass
// (Prompts/01-COMPLETE_THE_SET_PLAN.md §5): a customer whose credit is at
// least MinCreditUSD is offered the Pass at PriceUSD. Tier 0 is the full price
// with a threshold of 0 and keeps today's product IDs.
type Tier struct {
	MinCreditUSD float64 `json:"min_credit_usd"`
	PriceUSD     float64 `json:"price_usd"`
}

// Cents converts a USD amount from the catalog to whole cents. Every
// comparison and sum of money goes through cents so float noise (0.1+0.2)
// never decides a tier or fails a value check.
func Cents(usd float64) int64 { return int64(math.Round(usd * 100)) }

// USD formats cents as a dollar amount with two decimals.
func USD(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

// Tiers returns the lifetime tiers. A catalog without lifetime_tiers behaves
// as before tiers existed: a single tier 0 at lifetime_usd.
func (p Pass) Tiers() []Tier {
	if len(p.LifetimeTiers) == 0 {
		return []Tier{{MinCreditUSD: 0, PriceUSD: p.LifetimeUSD}}
	}
	return p.LifetimeTiers
}

// TierForCredit returns the index and the tier offered for a credit in cents:
// the highest tier whose threshold the credit meets. A negative credit counts
// as zero, so the answer is always at least tier 0.
func (p Pass) TierForCredit(creditCents int64) (int, Tier) {
	tiers := p.Tiers()
	k := 0
	for i, t := range tiers {
		if creditCents >= Cents(t.MinCreditUSD) {
			k = i
		}
	}
	return k, tiers[k]
}

// TierProductIDs are the lifetime store IDs of tier k for one app.
type TierProductIDs struct {
	IOS     string
	Android string
}

const tierSuffix = ".s"

// TierProductIDsFor derives the lifetime product IDs of tier k: tier 0 is
// today's `com.ol1n.pass.lifetime.<slug>` / `pass_lifetime`, tier k ≥ 1 is
// `com.ol1n.pass.lifetime.<slug>.s<k>` / `pass_lifetime_s<k>`.
func TierProductIDsFor(slug string, k int) TierProductIDs {
	base := ProductIDsFor(slug)
	if k == 0 {
		return TierProductIDs{IOS: base.IOSLifetime, Android: base.AndroidLifetime}
	}
	n := strconv.Itoa(k)
	return TierProductIDs{IOS: base.IOSLifetime + tierSuffix + n, Android: AndroidLifetimeSKU + "_s" + n}
}

// TierOfIOSProduct parses `<slug>.s<k>` (the part after
// `com.ol1n.pass.lifetime.`) into slug and k; a plain slug is tier 0.
func TierOfIOSProduct(rest string) (slug string, k int) {
	i := strings.LastIndex(rest, tierSuffix)
	if i < 0 {
		return rest, 0
	}
	n, err := strconv.Atoi(rest[i+len(tierSuffix):])
	if err != nil || n < 1 {
		return rest, 0
	}
	return rest[:i], n
}

// TierOfAndroidSKU returns the tier of a Play lifetime SKU, or false when the
// SKU is not a Pass lifetime product.
func TierOfAndroidSKU(sku string) (int, bool) {
	if sku == AndroidLifetimeSKU {
		return 0, true
	}
	rest, ok := strings.CutPrefix(sku, AndroidLifetimeSKU+"_s")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 {
		return 0, false
	}
	return n, true
}

func (p Pass) validateTiers(add func(string, ...any)) {
	if len(p.LifetimeTiers) == 0 {
		return
	}
	t0 := p.LifetimeTiers[0]
	if Cents(t0.MinCreditUSD) != 0 {
		add("pass.lifetime_tiers[0].min_credit_usd must be 0")
	}
	if Cents(t0.PriceUSD) != Cents(p.LifetimeUSD) {
		add("pass.lifetime_tiers[0].price_usd %s must equal pass.lifetime_usd %s", USD(Cents(t0.PriceUSD)), USD(Cents(p.LifetimeUSD)))
	}
	for i, t := range p.LifetimeTiers {
		if Cents(t.PriceUSD) <= 0 {
			add("pass.lifetime_tiers[%d].price_usd must be positive", i)
		}
		if i == 0 {
			continue
		}
		prev := p.LifetimeTiers[i-1]
		if Cents(t.MinCreditUSD) <= Cents(prev.MinCreditUSD) {
			add("pass.lifetime_tiers[%d].min_credit_usd must be above tier %d", i, i-1)
		}
		if Cents(t.PriceUSD) >= Cents(prev.PriceUSD) {
			add("pass.lifetime_tiers[%d].price_usd must be below tier %d", i, i-1)
		}
		// The discount is the credit rounded down to a step, never more
		// than the customer has spent.
		if Cents(t0.PriceUSD)-Cents(t.PriceUSD) > Cents(t.MinCreditUSD) {
			add("pass.lifetime_tiers[%d]: discount %s exceeds min_credit_usd %s", i,
				USD(Cents(t0.PriceUSD)-Cents(t.PriceUSD)), USD(Cents(t.MinCreditUSD)))
		}
	}
}
