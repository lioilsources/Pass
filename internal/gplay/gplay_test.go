package gplay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lioilsources/Pass/internal/catalog"
	"github.com/lioilsources/Pass/internal/catalogtest"
	"google.golang.org/api/androidpublisher/v3"
	"google.golang.org/api/option"
)

func TestMoney(t *testing.T) {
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
		"onetimeproducts.patch com.ab.kiran/pass_lifetime (listings,purchaseOptions) {option buy, US 49.99 USD",
		"onetimeproducts.patch com.ab.kiran/pass_lifetime_s1 (listings,purchaseOptions) {option buy, US 39.99 USD",
		"onetimeproducts.patch com.ab.kiran/pass_lifetime_s3 (listings,purchaseOptions) {option buy, US 19.99 USD",
		"monetization.subscriptions.create com.ab.kiran/pass_yearly {basePlan yearly P1Y, US 14.99 USD, other regions 14.99 USD / 13.79 EUR",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

type fake struct {
	inapps map[string]*androidpublisher.OneTimeProduct
	subs   map[string]*androidpublisher.Subscription
	writes int

	failActivate bool
}

func (f *fake) GetOneTime(_ context.Context, pkg, sku string) (*androidpublisher.OneTimeProduct, error) {
	if p, ok := f.inapps[pkg+"/"+sku]; ok {
		return p, nil
	}
	return nil, errNotFound
}

// ConvertPrices knows four countries at 1 USD = 25 CZK = 1 EUR.
func (f *fake) ConvertPrices(_ context.Context, _ string, usd *androidpublisher.Money) (*androidpublisher.ConvertRegionPricesResponse, error) {
	eur := &androidpublisher.Money{CurrencyCode: "EUR", Units: usd.Units, Nanos: usd.Nanos}
	return &androidpublisher.ConvertRegionPricesResponse{
		RegionVersion: &androidpublisher.RegionsVersion{Version: "2025/03"},
		ConvertedRegionPrices: map[string]androidpublisher.ConvertedRegionPrice{
			"US": {Price: usd}, "DE": {Price: eur}, "SK": {Price: eur},
			"CZ": {Price: Money(float64(usd.Units+1)*25, "CZK")},
		},
		ConvertedOtherRegionsPrice: &androidpublisher.ConvertedOtherRegionsPrice{UsdPrice: usd, EurPrice: eur},
	}, nil
}
func (f *fake) PutOneTime(_ context.Context, pkg string, p *androidpublisher.OneTimeProduct, _ string) error {
	if f.inapps[pkg+"/"+p.ProductId] == nil {
		p.PurchaseOptions[0].State = stateDraft
	}
	f.inapps[pkg+"/"+p.ProductId] = p
	f.writes++
	return nil
}
func (f *fake) ActivateOption(_ context.Context, pkg, sku, optionID string) error {
	if f.failActivate {
		return errors.New("activation refused")
	}
	for _, o := range f.inapps[pkg+"/"+sku].PurchaseOptions {
		if o.PurchaseOptionId == optionID {
			o.State = "ACTIVE"
		}
	}
	return nil
}

func price(t *testing.T, p *androidpublisher.OneTimeProduct, region string) string {
	t.Helper()
	m := priceIn(p.PurchaseOptions[0], region)
	if m == nil {
		t.Fatalf("no price in %s", region)
	}
	return moneyText(m)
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
	f := &fake{inapps: map[string]*androidpublisher.OneTimeProduct{}, subs: map[string]*androidpublisher.Subscription{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if f.writes != 5 { // pass_lifetime + pass_lifetime_s1..s3 + pass_yearly
		t.Fatalf("writes %d", f.writes)
	}
	for k, usd := range []string{"49.99 USD", "39.99 USD", "29.99 USD", "19.99 USD"} {
		sku := catalog.TierProductIDsFor(app.Slug, k).Android
		p := f.inapps[app.AndroidPackage+"/"+sku]
		if p == nil || price(t, p, "US") != usd || p.ProductId != sku || p.PurchaseOptions[0].State != "ACTIVE" {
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
	f := &fake{inapps: map[string]*androidpublisher.OneTimeProduct{}, subs: map[string]*androidpublisher.Subscription{}}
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
	existing := lifetimeProduct("com.ab.kiran", "pass_lifetime")
	existing.PurchaseOptions[0].RegionalPricingAndAvailabilityConfigs = []*regionConfig{{RegionCode: "US", Price: Money(44.99, "USD")}}
	f := &fake{inapps: map[string]*androidpublisher.OneTimeProduct{"com.ab.kiran/pass_lifetime": existing}, subs: map[string]*androidpublisher.Subscription{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, *cat.Find("kirian"), cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if got := price(t, f.inapps["com.ab.kiran/pass_lifetime"], "US"); got != "44.99 USD" || f.writes != 4 {
		t.Fatalf("writes %d, price %s", f.writes, got)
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
	f := &fake{inapps: map[string]*androidpublisher.OneTimeProduct{}, subs: map[string]*androidpublisher.Subscription{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	p := f.inapps["com.ab.kiran/pass_lifetime"]
	if price(t, p, "US") != "24.99 USD" || price(t, p, "CZ") != "499.00 CZK" || price(t, p, "SK") != "24.99 EUR" {
		t.Fatal(price(t, p, "US"), price(t, p, "CZ"), price(t, p, "SK"))
	}
	// As if made in Play Console: other option id, one country not for sale.
	opt := p.PurchaseOptions[0]
	opt.PurchaseOptionId = "legacy-base"
	for _, c := range opt.RegionalPricingAndAvailabilityConfigs {
		if c.RegionCode == "SK" {
			c.Availability = "NO_LONGER_AVAILABLE"
		}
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
	if price(t, p, "US") != "49.99 USD" || price(t, p, "CZ") != "1250.00 CZK" || p.PurchaseOptions[0].NewRegionsConfig.UsdPrice.Units != 49 || f.writes != 3 {
		t.Fatalf("%s %s, writes %d", price(t, p, "US"), price(t, p, "CZ"), f.writes)
	}
	for _, c := range p.PurchaseOptions[0].RegionalPricingAndAvailabilityConfigs {
		if want := map[bool]string{true: "NO_LONGER_AVAILABLE", false: available}[c.RegionCode == "SK"]; c.Availability != want {
			t.Errorf("%s: %s, want %s", c.RegionCode, c.Availability, want)
		}
	}
	if n := len(p.PurchaseOptions[0].RegionalPricingAndAvailabilityConfigs); n != 4 || p.PurchaseOptions[0].PurchaseOptionId != "legacy-base" {
		t.Fatalf("%d countries, option %s", n, p.PurchaseOptions[0].PurchaseOptionId)
	}
}

// A product left as a draft by a failed activation is activated by the next run.
func TestProvisionFinishesDraft(t *testing.T) {
	cat, _ := catalog.Default()
	cat.Pass.YearlyUSD = 0
	app := *cat.Find("mirrorbooth")
	f := &fake{inapps: map[string]*androidpublisher.OneTimeProduct{}, failActivate: true}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, app, cat.Pass, &out); err == nil {
		t.Fatal("failed activation not reported")
	}
	f.failActivate = false
	if err := Provision(context.Background(), f, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if p := f.inapps["com.ab.mirrorbooth/pass_lifetime"]; p.PurchaseOptions[0].State != "ACTIVE" || f.writes != 1 {
		t.Fatalf("state %s, writes %d", p.PurchaseOptions[0].State, f.writes)
	}
}

// A catalog currency Play does not use in that country stops before any write.
func TestProvisionWrongCurrency(t *testing.T) {
	cat, _ := catalog.Default()
	cat.Pass.Intro = &catalog.Intro{PriceUSD: 19.99, Ends: "2027-01-31",
		Regional: []catalog.RegionalPrice{{Territory: "CZE", Region: "CZ", Currency: "EUR", Amount: 19}}}
	f := &fake{inapps: map[string]*androidpublisher.OneTimeProduct{}}
	err := Provision(context.Background(), f, *cat.Find("kirian"), cat.Pass, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "CZ: Play sells in CZK, the catalog has EUR") || f.writes != 0 {
		t.Fatalf("writes %d, err %v", f.writes, err)
	}
}

// Live sends what Play's one-time product API expects.
func TestLiveRequests(t *testing.T) {
	var got []string
	var body androidpublisher.OneTimeProduct
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet:
			w.WriteHeader(404)
			w.Write([]byte(`{"error":{"code":404}}`))
		case strings.HasSuffix(r.URL.Path, ":convertRegionPrices"):
			w.Write([]byte(`{"convertedRegionPrices":{"CZ":{"regionCode":"CZ","price":{"currencyCode":"CZK","units":"549"}}},"regionVersion":{"version":"2025/03"}}`))
		case r.Method == http.MethodPatch:
			q := r.URL.Query()
			if q.Get("allowMissing") != "true" || q.Get("regionsVersion.version") != "2025/03" || q.Get("updateMask") != oneTimeMask {
				t.Errorf("query %s", r.URL.RawQuery)
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			w.Write([]byte(`{}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	svc, err := androidpublisher.NewService(context.Background(), option.WithEndpoint(srv.URL), option.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	cat, _ := catalog.Default()
	cat.Pass.YearlyUSD, cat.Pass.LifetimeTiers = 0, nil
	cat.Pass.Intro = &catalog.Intro{PriceUSD: 19.99, Ends: "2027-01-31",
		Regional: []catalog.RegionalPrice{{Territory: "CZE", Region: "CZ", Currency: "CZK", Amount: 499}}}
	if err := Provision(context.Background(), &Live{S: svc}, *cat.Find("mirrorbooth"), cat.Pass, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || !strings.HasPrefix(got[2], "PATCH ") || !strings.HasSuffix(got[3], "pass_lifetime/purchaseOptions:batchUpdateStates") {
		t.Fatalf("%q", got)
	}
	if price(t, &body, "CZ") != "499.00 CZK" || price(t, &body, "US") != "19.99 USD" || !body.PurchaseOptions[0].BuyOption.LegacyCompatible {
		t.Fatalf("%+v", body.PurchaseOptions[0])
	}
}

// Only the countries listed in the catalog move, and only when they differ.
func TestSyncIntro(t *testing.T) {
	cat, _ := catalog.Default()
	cat.Pass.YearlyUSD = 0
	cat.Pass.Intro = &catalog.Intro{PriceUSD: 19.99, Ends: "2027-01-31",
		Regional: []catalog.RegionalPrice{{Territory: "CZE", Region: "CZ", Currency: "CZK", Amount: 499}}}
	app := *cat.Find("kirian")
	f := &fake{inapps: map[string]*androidpublisher.OneTimeProduct{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), f, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	cat.Pass.Intro.Regional[0].Amount = 490
	for range 2 { // the second run finds nothing to change
		if err := SyncIntro(context.Background(), f, app, *cat.Pass.Intro, &out); err != nil {
			t.Fatal(err)
		}
	}
	p := f.inapps["com.ab.kiran/pass_lifetime"]
	if price(t, p, "CZ") != "490.00 CZK" || price(t, p, "SK") != "19.99 EUR" || price(t, p, "US") != "19.99 USD" || f.writes != 2 {
		t.Fatalf("CZ %s, SK %s, writes %d", price(t, p, "CZ"), price(t, p, "SK"), f.writes)
	}
	if !strings.Contains(out.String(), "CZ 499.00 CZK → 490.00 CZK") {
		t.Fatal(out.String())
	}

	if err := EndIntro(context.Background(), f, app, cat.Pass, &out); err != nil {
		t.Fatal(err)
	}
	if err := SyncIntro(context.Background(), f, app, *cat.Pass.Intro, &out); err == nil || f.writes != 3 {
		t.Fatalf("full price lowered: %v, writes %d", err, f.writes)
	}
}

// Play refuses a product without a listing in the app's default language,
// which is Czech for some Ol1n apps.
func TestListingsCoverEnglishAndCzech(t *testing.T) {
	langs := map[string]bool{}
	for _, l := range lifetimeProduct("com.ol1n.x", "pass_lifetime").Listings {
		langs[l.LanguageCode] = true
	}
	if !langs["en-US"] || !langs["cs-CZ"] {
		t.Fatalf("lifetime listings = %v, want en-US and cs-CZ", langs)
	}
}
