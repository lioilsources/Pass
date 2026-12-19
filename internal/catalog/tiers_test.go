package catalog

import (
	"fmt"
	"strings"
	"testing"
)

func testPass() Pass {
	return Pass{LifetimeUSD: 49.99, LifetimeTiers: []Tier{
		{MinCreditUSD: 0, PriceUSD: 49.99},
		{MinCreditUSD: 10, PriceUSD: 39.99},
		{MinCreditUSD: 20, PriceUSD: 29.99},
		{MinCreditUSD: 30, PriceUSD: 19.99},
	}}
}

func TestCents(t *testing.T) {
	for _, tc := range []struct {
		usd  float64
		want int64
	}{{0, 0}, {0.99, 99}, {9.99, 999}, {10, 1000}, {49.99, 4999}, {0.1 + 0.2, 30}, {13.86, 1386}} {
		if got := Cents(tc.usd); got != tc.want {
			t.Errorf("Cents(%v) = %d, want %d", tc.usd, got, tc.want)
		}
	}
	if USD(4999) != "49.99" || USD(5) != "0.05" || USD(-120) != "-1.20" {
		t.Fatal(USD(4999), USD(5), USD(-120))
	}
}

func TestTierForCredit(t *testing.T) {
	p := testPass()
	for _, tc := range []struct {
		credit    int64 // cents
		wantK     int
		wantPrice int64
	}{
		{-100, 0, 4999},
		{0, 0, 4999},
		{999, 0, 4999}, // 9.99: one cent short of tier 1
		{1000, 1, 3999},
		{1001, 1, 3999},
		{1999, 1, 3999},
		{2000, 2, 2999},
		{2100, 2, 2999}, // 21 USD → lifetime_s2
		{2999, 2, 2999},
		{3000, 3, 1999},
		{3564, 3, 1999},
		{100000, 3, 1999}, // far above the last tier stays at the floor
	} {
		k, tier := p.TierForCredit(tc.credit)
		if k != tc.wantK || Cents(tier.PriceUSD) != tc.wantPrice {
			t.Errorf("credit %s: got tier %d at %s, want %d at %s", USD(tc.credit), k, USD(Cents(tier.PriceUSD)), tc.wantK, USD(tc.wantPrice))
		}
	}
}

// Without lifetime_tiers the catalog behaves as before tiers existed.
func TestNoTiersIsTodaysBehaviour(t *testing.T) {
	p := Pass{LifetimeUSD: 49.99}
	if ts := p.Tiers(); len(ts) != 1 || Cents(ts[0].PriceUSD) != 4999 || ts[0].MinCreditUSD != 0 {
		t.Fatalf("%+v", ts)
	}
	k, tier := p.TierForCredit(100000)
	if k != 0 || Cents(tier.PriceUSD) != 4999 {
		t.Fatalf("tier %d %+v", k, tier)
	}
	var errs []string
	p.validateTiers(func(f string, a ...any) { errs = append(errs, f) })
	if len(errs) != 0 {
		t.Fatal(errs)
	}

	c, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	c.Pass.LifetimeTiers = nil
	for i := range c.Apps {
		c.Apps[i].Products = nil
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("catalog without tiers and products must stay valid: %v", err)
	}
	if s, ok := c.SlugForProduct("com.ol1n.pass.lifetime.kirian.s1"); ok {
		t.Fatalf("tier product must not map without tiers: %q", s)
	}
}

func TestTierProductIDs(t *testing.T) {
	for _, tc := range []struct {
		k            int
		ios, android string
	}{
		{0, "com.ol1n.pass.lifetime.kirian", "pass_lifetime"},
		{1, "com.ol1n.pass.lifetime.kirian.s1", "pass_lifetime_s1"},
		{3, "com.ol1n.pass.lifetime.kirian.s3", "pass_lifetime_s3"},
	} {
		got := TierProductIDsFor("kirian", tc.k)
		if got.IOS != tc.ios || got.Android != tc.android {
			t.Errorf("tier %d: %+v", tc.k, got)
		}
		if slug, k := TierOfIOSProduct(strings.TrimPrefix(tc.ios, "com.ol1n.pass.lifetime.")); slug != "kirian" || k != tc.k {
			t.Errorf("TierOfIOSProduct(%s) = %s %d", tc.ios, slug, k)
		}
		if k, ok := TierOfAndroidSKU(tc.android); !ok || k != tc.k {
			t.Errorf("TierOfAndroidSKU(%s) = %d %v", tc.android, k, ok)
		}
	}
	for _, bad := range []string{"pass_yearly", "pass_lifetime_s0", "pass_lifetime_sx", "pass_lifetime_"} {
		if _, ok := TierOfAndroidSKU(bad); ok {
			t.Errorf("%s must not be a lifetime tier", bad)
		}
	}
	c, _ := Default()
	c.Pass.LifetimeTiers = testPass().LifetimeTiers
	for id, want := range map[string]string{
		"com.ol1n.pass.lifetime.kirian.s3": "kirian",
		"com.ol1n.pass.lifetime.lexify":    "lexify",
	} {
		if s, ok := c.SlugForProduct(id); !ok || s != want {
			t.Errorf("SlugForProduct(%s) = %q %v", id, s, ok)
		}
	}
	for _, id := range []string{"com.ol1n.pass.lifetime.kirian.s4", "com.ol1n.pass.yearly.kirian.s1", "com.ol1n.pass.lifetime.nope.s1"} {
		if s, ok := c.SlugForProduct(id); ok {
			t.Errorf("SlugForProduct(%s) = %q, want no match", id, s)
		}
	}
}

func TestValidateTiers(t *testing.T) {
	for name, tc := range map[string]struct {
		tiers []Tier
		want  string
	}{
		"tier 0 threshold":      {[]Tier{{5, 49.99}}, "min_credit_usd must be 0"},
		"tier 0 price":          {[]Tier{{0, 44.99}}, "must equal pass.lifetime_usd"},
		"threshold not rising":  {[]Tier{{0, 49.99}, {10, 39.99}, {10, 29.99}}, "must be above tier 1"},
		"price not falling":     {[]Tier{{0, 49.99}, {10, 49.99}}, "must be below tier 0"},
		"discount above credit": {[]Tier{{0, 49.99}, {5, 39.99}}, "exceeds min_credit_usd"},
		"non-positive price":    {[]Tier{{0, 49.99}, {60, 0}}, "price_usd must be positive"},
	} {
		p := Pass{LifetimeUSD: 49.99, LifetimeTiers: tc.tiers}
		var errs []string
		p.validateTiers(func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) })
		if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: want %q in %v", name, tc.want, errs)
		}
	}
	var errs []string
	tp := testPass()
	tp.validateTiers(func(f string, a ...any) { errs = append(errs, f) })
	if len(errs) != 0 {
		t.Fatal(errs)
	}
}
