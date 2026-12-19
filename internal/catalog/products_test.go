package catalog

import (
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func validateApp(a App) string {
	var errs []string
	a.validateProducts("app", func(f string, args ...any) { errs = append(errs, f) })
	return strings.Join(errs, "\n")
}

func TestValueCountsSinglesWithoutAllBundle(t *testing.T) {
	a := App{
		UnlockValueUSD: ptr(1.98),
		Products: []Product{
			{IOS: "com.ol1n.x.a", Android: "com.ol1n.x.a", PriceUSD: 0.99, Kind: KindSingle, Approved: ptr(true)},
			{IOS: "com.ol1n.x.b", Android: "com.ol1n.x.b", PriceUSD: 0.99, Kind: KindSingle, Approved: ptr(true)},
			{IOS: "com.ol1n.x.c", Android: "com.ol1n.x.c", PriceUSD: 0.99, Kind: KindSingle, Approved: ptr(false)},
			{IOS: "com.ol1n.x.all", Android: "com.ol1n.x.all", PriceUSD: 4.99, Kind: KindAllBundle, Approved: ptr(true)},
			{IOS: "com.ol1n.x.all_s1", Android: "com.ol1n.x.all_s1", PriceUSD: 3.99, Kind: KindAllBundle},
		},
	}
	if low, high, exact := a.ValueRangeCents(); low != 198 || high != 198 || !exact {
		t.Fatalf("range %d %d %v", low, high, exact)
	}
	if e := validateApp(a); e != "" {
		t.Fatal(e)
	}
	a.UnlockValueUSD = ptr(6.97) // counting the bundle would be wrong
	if e := validateApp(a); !strings.Contains(e, "must equal the sum") {
		t.Fatalf("got %q", e)
	}
	// Unknown approval turns the exact check into a range.
	a.Products[2].Approved = nil
	a.UnlockValueUSD = ptr(1.98)
	if low, high, exact := a.ValueRangeCents(); low != 198 || high != 297 || exact {
		t.Fatalf("range %d %d %v", low, high, exact)
	}
	if e := validateApp(a); e != "" {
		t.Fatal(e)
	}
	a.UnlockValueUSD = ptr(3.96)
	if e := validateApp(a); !strings.Contains(e, "outside") {
		t.Fatalf("got %q", e)
	}
}

func TestValidateProducts(t *testing.T) {
	a := App{Products: []Product{
		{IOS: "com.ol1n.x.A", Android: "com.ol1n.x.a", PriceUSD: 0.99, Kind: KindSingle},
		{IOS: "com.ol1n.x.b", Android: "com.ol1n.x.a", PriceUSD: 0, Kind: "bundle"},
		{IOS: "com.ol1n.pass.lifetime.x", Android: "pass_lifetime", PriceUSD: 1, Kind: KindSingle},
	}}
	e := validateApp(a)
	for _, want := range []string{"must match", "duplicate %s id", "price_usd must be positive", "kind %q must be", "is a Pass product"} {
		if !strings.Contains(e, want) {
			t.Errorf("missing %q in\n%s", want, e)
		}
	}
	if !(Product{}).AndroidVerified() || (Product{Verified: ptr(false)}).AndroidVerified() {
		t.Fatal("AndroidVerified")
	}
}

func TestDefaultCatalogProducts(t *testing.T) {
	c, _ := Default()
	k := c.Find("kirian")
	var single, bundle int
	for _, p := range k.Products {
		switch p.Kind {
		case KindSingle:
			single++
		case KindAllBundle:
			bundle++
		}
	}
	if single != 21 || bundle != 5 {
		t.Fatalf("kirian: %d single, %d all_bundle", single, bundle)
	}
	// The Pass launches at one price; tiers stay off in the shipped catalog.
	if len(c.Pass.LifetimeTiers) != 0 {
		t.Fatalf("tiers: %+v", c.Pass.LifetimeTiers)
	}
	if _, tier := testPass().TierForCredit(2100); Cents(tier.PriceUSD) != 2999 {
		t.Fatalf("21 USD credit → %v", tier.PriceUSD)
	}
}
