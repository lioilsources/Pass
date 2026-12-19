package gplay

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/lioilsources/Pass/internal/catalog"
	"github.com/lioilsources/Pass/internal/catalogtest"
	"google.golang.org/api/androidpublisher/v3"
)

func TestMoneyAndMicros(t *testing.T) {
	if Micros(49) != "49000000" || Micros(49.99) != "49990000" || Micros(14.99) != "14990000" {
		t.Fatal(Micros(49), Micros(14.99))
	}
	m := Money(14.99, "USD")
	if m.Units != 14 || m.Nanos != 990_000_000 || m.CurrencyCode != "USD" {
		t.Fatalf("%+v", m)
	}
}

func TestPlanDeterministic(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	app := *cat.Find("kirian")
	var a, b bytes.Buffer
	if err := Plan(app, cat.Pass, &a); err != nil {
		t.Fatal(err)
	}
	Plan(app, cat.Pass, &b)
	if a.String() != b.String() {
		t.Fatal("non-deterministic")
	}
	out := a.String()
	for _, want := range []string{
		"inappproducts.insert com.ab.kiran/pass_lifetime {managedUser, active, USD 49990000 micros",
		"inappproducts.insert com.ab.kiran/pass_lifetime_s1 {managedUser, active, USD 39990000 micros",
		"inappproducts.insert com.ab.kiran/pass_lifetime_s3 {managedUser, active, USD 19990000 micros",
		"monetization.subscriptions.create com.ab.kiran/pass_yearly {basePlan yearly P1Y, US 14.99 USD, other regions 14.99 USD / 13.79 EUR",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

type fake struct {
	inapps map[string]*androidpublisher.InAppProduct
	subs   map[string]*androidpublisher.Subscription
	writes int
}

func (f *fake) GetInApp(_ context.Context, pkg, sku string) (*androidpublisher.InAppProduct, error) {
	if p, ok := f.inapps[pkg+"/"+sku]; ok {
		return p, nil
	}
	return nil, errNotFound
}
func (f *fake) InsertInApp(_ context.Context, pkg string, p *androidpublisher.InAppProduct) error {
	f.inapps[pkg+"/"+p.Sku] = p
	f.writes++
	return nil
}
func (f *fake) UpdateInApp(_ context.Context, pkg string, p *androidpublisher.InAppProduct) error {
	f.inapps[pkg+"/"+p.Sku] = p
	f.writes++
	return nil
}
func (f *fake) GetSubscription(_ context.Context, pkg, id string) (*androidpublisher.Subscription, error) {
	if s, ok := f.subs[pkg+"/"+id]; ok {
		return s, nil
	}
	return nil, errNotFound
}
func (f *fake) CreateSubscription(_ context.Context, pkg, id string, s *androidpublisher.Subscription) error {
	f.subs[pkg+"/"+id] = s
	f.writes++
	return nil
}

func TestProvisionIdempotent(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	app := *cat.Find("lexify")
	f := &fake{inapps: map[string]*androidpublisher.InAppProduct{}, subs: map[string]*androidpublisher.Subscription{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if f.writes != 5 { // pass_lifetime + pass_lifetime_s1..s3 + pass_yearly
		t.Fatalf("writes %d", f.writes)
	}
	for k, usd := range []string{"49990000", "39990000", "29990000", "19990000"} {
		sku := catalog.TierProductIDsFor(app.Slug, k).Android
		p := f.inapps[app.AndroidPackage+"/"+sku]
		if p == nil || p.DefaultPrice.PriceMicros != usd || p.Sku != sku {
			t.Fatalf("tier %d: %+v", k, p)
		}
	}
	if err := Provision(context.Background(), f, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if f.writes != 5 {
		t.Fatalf("second run wrote: %d", f.writes)
	}
	if !strings.Contains(out.String(), "subscription pass_yearly exists in com.ab.duolingoCards") {
		t.Fatal(out.String())
	}
}

// Without lifetime_tiers only today's two products exist.
func TestProvisionWithoutTiers(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	cat.Pass.LifetimeTiers = nil
	f := &fake{inapps: map[string]*androidpublisher.InAppProduct{}, subs: map[string]*androidpublisher.Subscription{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, *cat.Find("kirian"), cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if f.writes != 2 || f.inapps["com.ab.kiran/pass_lifetime"] == nil {
		t.Fatalf("writes %d %v", f.writes, f.inapps)
	}
}

// An existing tier 0 product keeps whatever price it has; only tiers are added.
func TestProvisionKeepsExistingPrice(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	existing := LifetimeTierProduct("com.ab.kiran", "pass_lifetime", 44.99)
	f := &fake{inapps: map[string]*androidpublisher.InAppProduct{"com.ab.kiran/pass_lifetime": existing}, subs: map[string]*androidpublisher.Subscription{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, *cat.Find("kirian"), cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if f.inapps["com.ab.kiran/pass_lifetime"].DefaultPrice.PriceMicros != "44990000" || f.writes != 4 {
		t.Fatalf("writes %d, price %s", f.writes, f.inapps["com.ab.kiran/pass_lifetime"].DefaultPrice.PriceMicros)
	}
	if !strings.Contains(out.String(), "created one-time product pass_lifetime_s3 (tier 3) in com.ab.kiran (19.99 USD") {
		t.Fatal(out.String())
	}
}

func TestIntroPriceAndItsEnd(t *testing.T) {
	cat, _ := catalog.Default()
	cat.Pass.Intro = &catalog.Intro{PriceUSD: 24.99, Ends: "2027-01-31",
		Regional: []catalog.RegionalPrice{{Territory: "CZE", Region: "CZ", Currency: "CZK", Amount: 499}}}
	app := *cat.Find("kirian")
	f := &fake{inapps: map[string]*androidpublisher.InAppProduct{}, subs: map[string]*androidpublisher.Subscription{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	p := f.inapps["com.ab.kiran/pass_lifetime"]
	if p.DefaultPrice.PriceMicros != "24990000" || p.Prices["CZ"].PriceMicros != "499000000" || p.Prices["CZ"].Currency != "CZK" {
		t.Fatalf("%+v %+v", p.DefaultPrice, p.Prices)
	}
	if !strings.Contains(out.String(), "on 2027-02-01 run `passctl play intro end`") {
		t.Fatal(out.String())
	}

	for range 2 { // the second run finds the full price and writes nothing
		if err := EndIntro(context.Background(), f, app, cat.Pass, &out); err != nil {
			t.Fatal(err)
		}
	}
	p = f.inapps["com.ab.kiran/pass_lifetime"]
	if p.DefaultPrice.PriceMicros != "49990000" || len(p.Prices) != 0 || p.Listings[Language].Title != LifetimeName || f.writes != 3 {
		t.Fatalf("%+v, writes %d", p, f.writes)
	}
}
