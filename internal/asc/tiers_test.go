package asc

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/lioilsources/Pass/internal/catalog"
	"github.com/lioilsources/Pass/internal/catalogtest"
)

func TestPlanShowsTiers(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	var out bytes.Buffer
	if err := Plan(*cat.Find("kirian"), cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{
		"POST /v2/inAppPurchases {NON_CONSUMABLE, productId com.ol1n.pass.lifetime.kirian, name \"Ol1n Pass\"}",
		"POST /v2/inAppPurchases {NON_CONSUMABLE, productId com.ol1n.pass.lifetime.kirian.s1, name \"Ol1n Pass s1\"}",
		"POST /v2/inAppPurchases {NON_CONSUMABLE, productId com.ol1n.pass.lifetime.kirian.s2, name \"Ol1n Pass s2\"}",
		"POST /v2/inAppPurchases {NON_CONSUMABLE, productId com.ol1n.pass.lifetime.kirian.s3, name \"Ol1n Pass s3\"}",
		"customerPrice 39.99", "customerPrice 29.99", "customerPrice 19.99",
		"lifetime tier 3: com.ol1n.pass.lifetime.kirian.s3",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("plan missing %q\n%s", want, s)
		}
	}
	if strings.Contains(s, ".s4") {
		t.Errorf("only three tiers above 0:\n%s", s)
	}
}

// Without lifetime_tiers the plan is exactly what it was before tiers.
func TestPlanWithoutTiersIsUnchanged(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	cat.Pass.LifetimeTiers = nil
	cat.Pass.Intro = nil
	var out bytes.Buffer
	if err := Plan(*cat.Find("kirian"), cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if strings.Contains(s, ".s1") {
		t.Fatalf("tier product without tiers:\n%s", s)
	}
	// header + one tier line + 24 steps
	if n := strings.Count(s, "\n"); n != 26 {
		t.Errorf("expected 26 lines, got %d:\n%s", n, s)
	}
}

// memAPI keeps IAPs in memory; the subscription half is the Planner's.
type memAPI struct {
	schedule []SchedulePrice
	*Planner
	iaps    map[string]Resource
	priced  map[string]bool
	created []string
	pricing []string
}

// Currencies defaults to the Czech koruna, the only regional price in the fixture.
func (m *memAPI) Currencies(context.Context) (map[string]string, error) {
	if m.currencies != nil {
		return m.currencies, nil
	}
	return map[string]string{"CZE": "CZK"}, nil
}

func (m *memAPI) FindIAP(_ context.Context, _, productID string) (Resource, error) {
	if r, ok := m.iaps[productID]; ok {
		return r, nil
	}
	return Resource{}, errNotFound
}

func (m *memAPI) CreateIAP(_ context.Context, _, productID, name, note string) (Resource, error) {
	r := Resource{ID: productID, Attributes: map[string]any{"name": name}}
	m.iaps[productID] = r
	m.created = append(m.created, productID+" "+name)
	return r, nil
}

func (m *memAPI) HasIAPPriceSchedule(_ context.Context, iapID string) (bool, error) {
	return m.priced[iapID], nil
}

func (m *memAPI) IAPPricePoint(_ context.Context, iapID, _ string, price float64) (string, error) {
	m.pricing = append(m.pricing, iapID+" "+catalog.USD(catalog.Cents(price)))
	return "pp", nil
}

func (m *memAPI) CreateIAPPriceSchedule(_ context.Context, iapID, _ string, prices []SchedulePrice) error {
	m.schedule = prices
	m.priced[iapID] = true
	return nil
}

func TestProvisionTiers(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	app := *cat.Find("kirian")
	// Tier 0 exists already with its price: it must be left alone.
	m := &memAPI{
		Planner: &Planner{},
		iaps:    map[string]Resource{"com.ol1n.pass.lifetime.kirian": {ID: "com.ol1n.pass.lifetime.kirian"}},
		priced:  map[string]bool{"com.ol1n.pass.lifetime.kirian": true},
	}
	var out bytes.Buffer
	if err := Provision(context.Background(), m, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"com.ol1n.pass.lifetime.kirian.s1 Ol1n Pass s1",
		"com.ol1n.pass.lifetime.kirian.s2 Ol1n Pass s2",
		"com.ol1n.pass.lifetime.kirian.s3 Ol1n Pass s3",
	}
	if strings.Join(m.created, "|") != strings.Join(want, "|") {
		t.Fatalf("created %v", m.created)
	}
	if got := strings.Join(m.pricing, "|"); got != "com.ol1n.pass.lifetime.kirian.s1 39.99|com.ol1n.pass.lifetime.kirian.s2 29.99|com.ol1n.pass.lifetime.kirian.s3 19.99" {
		t.Fatalf("pricing %s", got)
	}
	if !strings.Contains(out.String(), TierReviewNote) || !strings.Contains(out.String(), "never promote com.ol1n.pass.lifetime.kirian.s2") {
		t.Fatal(out.String())
	}

	m.created, m.pricing = nil, nil
	if err := Provision(context.Background(), m, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if len(m.created)+len(m.pricing) != 0 {
		t.Fatalf("second run changed something: %v %v", m.created, m.pricing)
	}
}

func TestCountsSkipsAllBundles(t *testing.T) {
	for id, bundle := range map[string]bool{
		"com.ol1n.kiran.skins_all":                      true,
		"com.ol1n.kiran.skins_all_s3":                   true,
		"com.ol1n.duolingocards.decks_all":              true,
		"com.ol1n.duolingocards.decks_all_s4":           true,
		"com.ol1n.mirrorbooth.collection.all":           true,
		"com.ol1n.mirrorbooth.collection.all_unlock":    true,
		"com.ol1n.mirrorbooth.collection.all_unlock_s2": true,
		"com.ol1n.handwrittenStickers.pack.all":         true,
		"com.ol1n.handwrittenStickers.pack.all.s1":      true,
		"com.ol1n.kiran.skin_space_invaders":            false,
		"com.ol1n.duolingocards.deck.animals_sea":       false,
		"com.ol1n.mirrorbooth.collection.art_unlock":    false,
		"com.ol1n.mirrorbooth.collection.halftone":      false,
		"com.ol1n.handwrittenStickers.pack.s1":          false,
	} {
		if got := IsAllBundle(id); got != bundle {
			t.Errorf("IsAllBundle(%s) = %v, want %v", id, got, bundle)
		}
		iap := IAP{ProductID: id, Type: "NON_CONSUMABLE", State: "APPROVED", PriceUSD: 0.99, Priced: true}
		if iap.Counts() == bundle {
			t.Errorf("Counts(%s) = %v", id, iap.Counts())
		}
		if p := iap.CatalogProduct(); (p.Kind == catalog.KindAllBundle) != bundle || p.AndroidVerified() || !*p.Approved {
			t.Errorf("CatalogProduct(%s) = %+v", id, p)
		}
	}
	iaps := []IAP{
		{ProductID: "com.ol1n.kiran.skin_a", Type: "NON_CONSUMABLE", State: "APPROVED", PriceUSD: 0.99, Priced: true},
		{ProductID: "com.ol1n.kiran.skins_all", Type: "NON_CONSUMABLE", State: "APPROVED", PriceUSD: 4.99, Priced: true},
		{ProductID: "com.ol1n.kiran.skins_all_s1", Type: "NON_CONSUMABLE", State: "APPROVED", PriceUSD: 3.99, Priced: true},
	}
	if got := UnlockValueUSD(iaps); got != 0.99 {
		t.Fatalf("UnlockValueUSD = %v", got)
	}
}

// SyncIntro replaces an existing schedule, and creates no products.
func TestSyncIntroReplacesSchedule(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	cat.Pass.LifetimeTiers = nil
	cat.Pass.Intro = &catalog.Intro{PriceUSD: 19.99, Ends: "2027-01-31", Regional: []catalog.RegionalPrice{
		{Territory: "CZE", Currency: "CZK", Amount: 499}, {Territory: "UKR", Currency: "UAH", Amount: 899}}}
	id := "com.ol1n.pass.lifetime.kirian"
	m := &memAPI{
		Planner: &Planner{currencies: map[string]string{"CZE": "CZK", "UKR": "USD"}},
		iaps:    map[string]Resource{id: {ID: id}},
		priced:  map[string]bool{id: true},
	}
	var out bytes.Buffer
	if err := SyncIntro(context.Background(), m, *cat.Find("kirian"), cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if len(m.schedule) != 3 || m.schedule[2].End != "2027-02-01" || len(m.created) != 0 {
		t.Fatalf("%+v %v", m.schedule, m.created)
	}
	delete(m.iaps, id)
	if err := SyncIntro(context.Background(), m, *cat.Find("kirian"), cat.Pass, &out); err == nil {
		t.Error("missing product accepted")
	}
}
