// Package gplay creates the Ol1n Pass products on Google Play
// (docs/CONTRACTS.md §2, §5) through the official Android Publisher v3 client:
// the one-time product `pass_lifetime` and the subscription `pass_yearly` with
// base plan `yearly`. Like asc, the provisioner talks to an API interface so a
// plan can run without network.
package gplay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/lioilsources/Pass/internal/catalog"
	"google.golang.org/api/androidpublisher/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
)

// Text shared by the products.
const (
	Language     = "en-US"
	LifetimeName = "Ol1n Pass"
	YearlyName   = "Ol1n Pass Yearly"
	LifetimeDesc = "Unlocks all premium features in every app by Ol1n, including apps released later. Current list: olin.now/pass"
	YearlyDesc   = "One year of all premium features in every app by Ol1n, including apps released later. Current list: olin.now/pass"
	// Play refuses a product without a listing in the app's default language;
	// most Ol1n apps default to English, some to Czech, so both are sent.
	LanguageCS     = "cs-CZ"
	LifetimeDescCS = "Odemkne všechny prémiové funkce ve všech appkách od Ol1n, i v těch, které teprve vyjdou. Aktuální seznam: olin.now/pass"
	YearlyNameCS   = "Ol1n Pass na rok"
	YearlyDescCS   = "Rok všech prémiových funkcí ve všech appkách od Ol1n, i v těch, které teprve vyjdou. Aktuální seznam: olin.now/pass"
	// Google asks for an explicit EUR price for the "other regions" bucket; we
	// derive it from USD at a fixed, rounded rate so the plan stays deterministic.
	// Adjust in Play Console if the rate drifts a lot.
	eurPerUSD = 0.92

	// BuyOption is the purchase option of every one-time product passctl creates.
	BuyOption   = "buy"
	available   = "AVAILABLE"
	stateDraft  = "DRAFT"
	oneTimeMask = "listings,purchaseOptions"
)

var errNotFound = errors.New("gplay: not found")

// IsNotFound reports a missing product.
func IsNotFound(err error) bool {
	if errors.Is(err, errNotFound) {
		return true
	}
	var ge *googleapi.Error
	return errors.As(err, &ge) && ge.Code == 404
}

// API is what the provisioner needs.
type API interface {
	GetOneTime(ctx context.Context, pkg, sku string) (*androidpublisher.OneTimeProduct, error)
	// ConvertPrices converts a USD price to every country Play sells in.
	ConvertPrices(ctx context.Context, pkg string, usd *androidpublisher.Money) (*androidpublisher.ConvertRegionPricesResponse, error)
	// PutOneTime creates the product or updates the fields in mask.
	PutOneTime(ctx context.Context, pkg string, p *androidpublisher.OneTimeProduct, mask string) error
	ActivateOption(ctx context.Context, pkg, sku, optionID string) error
	GetSubscription(ctx context.Context, pkg, productID string) (*androidpublisher.Subscription, error)
	CreateSubscription(ctx context.Context, pkg, productID string, s *androidpublisher.Subscription) error
}

// Money converts an amount to the Money type (units + nanos).
func Money(amount float64, currency string) *androidpublisher.Money {
	units := math.Floor(amount)
	nanos := int64(math.Round((amount - units) * 1e9))
	return &androidpublisher.Money{CurrencyCode: currency, Units: int64(units), Nanos: nanos}
}

type regionConfig = androidpublisher.OneTimeProductPurchaseOptionRegionalPricingAndAvailabilityConfig

// lifetimeProduct builds the one-time product of one lifetime tier, bought once
// through a single purchase option that older billing flows see as well.
func lifetimeProduct(pkg, sku string) *androidpublisher.OneTimeProduct {
	return &androidpublisher.OneTimeProduct{
		PackageName: pkg,
		ProductId:   sku,
		Listings: []*androidpublisher.OneTimeProductListing{
			{LanguageCode: Language, Title: LifetimeName, Description: LifetimeDesc},
			{LanguageCode: LanguageCS, Title: LifetimeName, Description: LifetimeDescCS},
		},
		PurchaseOptions: []*androidpublisher.OneTimeProductPurchaseOption{{
			PurchaseOptionId: BuyOption,
			BuyOption:        &androidpublisher.OneTimeProductBuyPurchaseOption{LegacyCompatible: true},
		}},
	}
}

// setPrices prices a purchase option in every country: USD converted by Play,
// except for the countries with a price of their own. Countries already
// configured keep their availability.
func setPrices(ctx context.Context, api API, p *androidpublisher.OneTimeProduct, opt *androidpublisher.OneTimeProductPurchaseOption, usd float64, regional []catalog.RegionalPrice) error {
	base := Money(usd, "USD")
	conv, err := api.ConvertPrices(ctx, p.PackageName, base)
	if err != nil {
		return fmt.Errorf("convert %.2f USD: %w", usd, err)
	}
	prices := map[string]*androidpublisher.Money{}
	for region, c := range conv.ConvertedRegionPrices {
		prices[region] = c.Price
	}
	prices["US"] = base
	var wrong []error
	for _, r := range regional {
		if c := prices[r.Region]; c != nil && c.CurrencyCode != r.Currency {
			wrong = append(wrong, fmt.Errorf("%s: Play sells in %s, the catalog has %s", r.Region, c.CurrencyCode, r.Currency))
		}
		prices[r.Region] = Money(r.Amount, r.Currency)
	}
	if err := errors.Join(wrong...); err != nil {
		return err
	}

	for _, c := range opt.RegionalPricingAndAvailabilityConfigs {
		if m, ok := prices[c.RegionCode]; ok {
			c.Price = m
			delete(prices, c.RegionCode)
		}
	}
	for _, region := range slices.Sorted(maps.Keys(prices)) {
		opt.RegionalPricingAndAvailabilityConfigs = append(opt.RegionalPricingAndAvailabilityConfigs,
			&regionConfig{RegionCode: region, Availability: available, Price: prices[region]})
	}
	if o := conv.ConvertedOtherRegionsPrice; o != nil {
		if opt.NewRegionsConfig == nil {
			opt.NewRegionsConfig = &androidpublisher.OneTimeProductPurchaseOptionNewRegionsConfig{Availability: available}
		}
		opt.NewRegionsConfig.UsdPrice, opt.NewRegionsConfig.EurPrice = o.UsdPrice, o.EurPrice
	}
	p.RegionsVersion = conv.RegionVersion
	return nil
}

// buyOption is the option the apps sell: the one older billing flows see, else
// the only one that can be bought. The product may come from Play Console, so
// its id is not necessarily BuyOption.
func buyOption(p *androidpublisher.OneTimeProduct) (*androidpublisher.OneTimeProductPurchaseOption, error) {
	var buys []*androidpublisher.OneTimeProductPurchaseOption
	for _, o := range p.PurchaseOptions {
		if o.BuyOption == nil {
			continue
		}
		if o.BuyOption.LegacyCompatible {
			return o, nil
		}
		buys = append(buys, o)
	}
	if len(buys) != 1 {
		return nil, fmt.Errorf("%s: %d purchase options can be bought and none is backwards compatible; fix it in Play Console", p.ProductId, len(buys))
	}
	return buys[0], nil
}

func priceIn(o *androidpublisher.OneTimeProductPurchaseOption, region string) *androidpublisher.Money {
	for _, c := range o.RegionalPricingAndAvailabilityConfigs {
		if c.RegionCode == region {
			return c.Price
		}
	}
	return nil
}

func sameMoney(a, b *androidpublisher.Money) bool {
	return a != nil && b != nil && a.CurrencyCode == b.CurrencyCode && a.Units == b.Units && a.Nanos == b.Nanos
}

// EndIntro puts the lifetime product of one app on the full price, converted
// anew for every country. It does nothing when the full price is already set.
// Play has no dated price for a one-time product outside of offers, and an
// offer would show the full price struck through.
func EndIntro(ctx context.Context, api API, app catalog.App, pass catalog.Pass, w io.Writer) error {
	pkg, sku := app.AndroidPackage, catalog.AndroidLifetimeSKU
	cur, err := api.GetOneTime(ctx, pkg, sku)
	if err != nil {
		return fmt.Errorf("get %s: %w", sku, err)
	}
	opt, err := buyOption(cur)
	if err != nil {
		return err
	}
	if sameMoney(priceIn(opt, "US"), Money(pass.LifetimeUSD, "USD")) {
		fmt.Fprintf(w, "%s in %s already costs %.2f USD\n", sku, pkg, pass.LifetimeUSD)
		return nil
	}
	if err := setPrices(ctx, api, cur, opt, pass.LifetimeUSD, nil); err != nil {
		return fmt.Errorf("price %s: %w", sku, err)
	}
	if err := api.PutOneTime(ctx, pkg, cur, "purchaseOptions"); err != nil {
		return fmt.Errorf("update %s: %w", sku, err)
	}
	fmt.Fprintf(w, "%s in %s raised to %.2f USD, other currencies converted anew\n", sku, pkg, pass.LifetimeUSD)
	return nil
}

// SyncIntro puts the countries with an introductory price of their own on the
// catalog's amounts. Every other price stays as it is, and nothing is written
// when they all match.
func SyncIntro(ctx context.Context, api API, app catalog.App, intro catalog.Intro, w io.Writer) error {
	pkg, sku := app.AndroidPackage, catalog.AndroidLifetimeSKU
	cur, err := api.GetOneTime(ctx, pkg, sku)
	if err != nil {
		return fmt.Errorf("get %s: %w", sku, err)
	}
	opt, err := buyOption(cur)
	if err != nil {
		return err
	}
	// A product on the full price must not fall back to the introductory one.
	if !sameMoney(priceIn(opt, "US"), Money(intro.PriceUSD, "USD")) {
		return fmt.Errorf("%s in %s does not cost %.2f USD in the US; not touching it", sku, pkg, intro.PriceUSD)
	}
	configs := map[string]*regionConfig{}
	for _, c := range opt.RegionalPricingAndAvailabilityConfigs {
		configs[c.RegionCode] = c
	}
	var changes []string
	for _, r := range intro.Regional {
		c, want := configs[r.Region], Money(r.Amount, r.Currency)
		if c == nil || c.Price == nil || c.Price.CurrencyCode != r.Currency {
			return fmt.Errorf("%s in %s has no %s price in %s", sku, pkg, r.Currency, r.Region)
		}
		if !sameMoney(c.Price, want) {
			changes = append(changes, fmt.Sprintf("%s %s → %s", r.Region, moneyText(c.Price), moneyText(want)))
			c.Price = want
		}
	}
	if len(changes) == 0 {
		fmt.Fprintf(w, "%s in %s: regional prices match the catalog\n", sku, pkg)
		return nil
	}
	if cur.RegionsVersion == nil {
		return fmt.Errorf("%s in %s has no regions version", sku, pkg)
	}
	if err := api.PutOneTime(ctx, pkg, cur, "purchaseOptions"); err != nil {
		return fmt.Errorf("update %s: %w", sku, err)
	}
	fmt.Fprintf(w, "%s in %s: %s\n", sku, pkg, strings.Join(changes, ", "))
	return nil
}

// YearlySubscription builds the subscription with its single base plan.
func YearlySubscription(pkg string, pass catalog.Pass) *androidpublisher.Subscription {
	eur := math.Round(pass.YearlyUSD*eurPerUSD*100) / 100
	return &androidpublisher.Subscription{
		PackageName: pkg,
		ProductId:   catalog.AndroidYearlySKU,
		Listings: []*androidpublisher.SubscriptionListing{
			{LanguageCode: Language, Title: YearlyName, Description: YearlyDesc},
			{LanguageCode: LanguageCS, Title: YearlyNameCS, Description: YearlyDescCS},
		},
		BasePlans: []*androidpublisher.BasePlan{{
			BasePlanId: pass.AndroidYearlyBasePlan,
			AutoRenewingBasePlanType: &androidpublisher.AutoRenewingBasePlanType{
				BillingPeriodDuration: "P1Y",
				GracePeriodDuration:   "P30D",
				ResubscribeState:      "RESUBSCRIBE_STATE_ACTIVE",
				ProrationMode:         "SUBSCRIPTION_PRORATION_MODE_CHARGE_ON_NEXT_BILLING_DATE",
				LegacyCompatible:      true,
			},
			RegionalConfigs: []*androidpublisher.RegionalBasePlanConfig{
				{RegionCode: "US", NewSubscriberAvailability: true, Price: Money(pass.YearlyUSD, "USD")},
			},
			OtherRegionsConfig: &androidpublisher.OtherRegionsBasePlanConfig{
				NewSubscriberAvailability: true,
				UsdPrice:                  Money(pass.YearlyUSD, "USD"),
				EurPrice:                  Money(eur, "EUR"),
			},
		}},
	}
}

// Provision creates whatever is missing for one app's package. A pass without
// a yearly price gets only the lifetime product.
func Provision(ctx context.Context, api API, app catalog.App, pass catalog.Pass, w io.Writer) error {
	pkg := app.AndroidPackage
	say := func(format string, args ...any) { fmt.Fprintf(w, format+"\n", args...) }

	// Tier 0 is pass_lifetime; tiers k ≥ 1 are pass_lifetime_s<k>. The price of
	// an existing product stays whatever it is.
	for k, tier := range pass.Tiers() {
		sku := catalog.TierProductIDsFor(app.Slug, k).Android
		cur, err := api.GetOneTime(ctx, pkg, sku)
		if err != nil && !IsNotFound(err) {
			return fmt.Errorf("get %s: %w", sku, err)
		}
		if err == nil {
			say("one-time product %s (tier %d) exists in %s", sku, k, pkg)
			// A run that stopped between creating and activating left a draft.
			if opt, err := buyOption(cur); err != nil {
				return err
			} else if opt.State == stateDraft {
				if err := api.ActivateOption(ctx, pkg, sku, opt.PurchaseOptionId); err != nil {
					return fmt.Errorf("activate %s: %w", sku, err)
				}
				say("activated %s, it was a draft", sku)
			}
			continue
		}
		usd, regional := tier.PriceUSD, []catalog.RegionalPrice(nil)
		if pass.Intro != nil {
			usd, regional = pass.Intro.PriceUSD, pass.Intro.Regional
		}
		product := lifetimeProduct(pkg, sku)
		if err := setPrices(ctx, api, product, product.PurchaseOptions[0], usd, regional); err != nil {
			return fmt.Errorf("price %s: %w", sku, err)
		}
		if err := api.PutOneTime(ctx, pkg, product, oneTimeMask); err != nil {
			return fmt.Errorf("create %s: %w", sku, err)
		}
		if err := api.ActivateOption(ctx, pkg, sku, BuyOption); err != nil {
			return fmt.Errorf("activate %s (created as a draft, run apply again): %w", sku, err)
		}
		if pass.Intro != nil {
			say("introductory price through %s; on %s run `passctl play intro end` to raise it to %.2f USD", pass.Intro.Ends, pass.Intro.FullPriceFrom(), tier.PriceUSD)
		}
		say("created one-time product %s (tier %d) in %s (%.2f USD, auto-converted to other currencies)", sku, k, pkg, usd)
	}

	if pass.YearlyUSD <= 0 {
		return nil
	}
	if _, err := api.GetSubscription(ctx, pkg, catalog.AndroidYearlySKU); IsNotFound(err) {
		if err := api.CreateSubscription(ctx, pkg, catalog.AndroidYearlySKU, YearlySubscription(pkg, pass)); err != nil {
			return fmt.Errorf("create %s: %w", catalog.AndroidYearlySKU, err)
		}
		say("created subscription %s with base plan %s in %s (%.2f USD / year)", catalog.AndroidYearlySKU, pass.AndroidYearlyBasePlan, pkg, pass.YearlyUSD)
		say("manual: the base plan is created in DRAFT; activate it in Play Console → Monetize → Subscriptions (the API has basePlans.activate, run it once the listing is reviewed).")
	} else if err != nil {
		return fmt.Errorf("get %s: %w", catalog.AndroidYearlySKU, err)
	} else {
		say("subscription %s exists in %s", catalog.AndroidYearlySKU, pkg)
	}
	say("manual: RevenueCat needs the Play service account with 'View financial data' + 'Manage orders' on this app; see docs/RUNBOOK.md.")
	return nil
}

// ---------------------------------------------------------------------------

// Live calls the real API.
type Live struct{ S *androidpublisher.Service }

// NewFromEnv reads GOOGLE_PLAY_SERVICE_ACCOUNT_JSON (a path, same name as
// PromoClown) and builds the client.
func NewFromEnv(ctx context.Context) (*Live, error) {
	path := os.Getenv("GOOGLE_PLAY_SERVICE_ACCOUNT_JSON")
	if path == "" {
		return nil, errors.New("gplay: GOOGLE_PLAY_SERVICE_ACCOUNT_JSON (path to the service account key) is required")
	}
	svc, err := androidpublisher.NewService(ctx, option.WithCredentialsFile(path), option.WithScopes(androidpublisher.AndroidpublisherScope))
	if err != nil {
		return nil, fmt.Errorf("gplay: %w", err)
	}
	return &Live{S: svc}, nil
}

func (l *Live) GetOneTime(ctx context.Context, pkg, sku string) (*androidpublisher.OneTimeProduct, error) {
	return l.S.Monetization.Onetimeproducts.Get(pkg, sku).Context(ctx).Do()
}

func (l *Live) ConvertPrices(ctx context.Context, pkg string, usd *androidpublisher.Money) (*androidpublisher.ConvertRegionPricesResponse, error) {
	r, err := l.S.Monetization.ConvertRegionPrices(pkg, &androidpublisher.ConvertRegionPricesRequest{Price: usd}).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	if r.RegionVersion == nil || len(r.ConvertedRegionPrices) == 0 {
		return nil, errors.New("gplay: Play returned no converted prices")
	}
	return r, nil
}

func (l *Live) PutOneTime(ctx context.Context, pkg string, p *androidpublisher.OneTimeProduct, mask string) error {
	_, err := l.S.Monetization.Onetimeproducts.Patch(pkg, p.ProductId, p).AllowMissing(true).
		UpdateMask(mask).RegionsVersionVersion(p.RegionsVersion.Version).Context(ctx).Do()
	return err
}

func (l *Live) ActivateOption(ctx context.Context, pkg, sku, optionID string) error {
	_, err := l.S.Monetization.Onetimeproducts.PurchaseOptions.BatchUpdateStates(pkg, sku, &androidpublisher.BatchUpdatePurchaseOptionStatesRequest{
		Requests: []*androidpublisher.UpdatePurchaseOptionStateRequest{{
			ActivatePurchaseOptionRequest: &androidpublisher.ActivatePurchaseOptionRequest{PackageName: pkg, ProductId: sku, PurchaseOptionId: optionID},
		}},
	}).Context(ctx).Do()
	return err
}

func (l *Live) GetSubscription(ctx context.Context, pkg, productID string) (*androidpublisher.Subscription, error) {
	return l.S.Monetization.Subscriptions.Get(pkg, productID).Context(ctx).Do()
}

func (l *Live) CreateSubscription(ctx context.Context, pkg, productID string, s *androidpublisher.Subscription) error {
	// regionsVersion "2022/02" is the value the v3 API documents for new
	// subscriptions; a newer version string is accepted as well.
	_, err := l.S.Monetization.Subscriptions.Create(pkg, s).ProductId(productID).RegionsVersionVersion("2022/02").Context(ctx).Do()
	return err
}

// ---------------------------------------------------------------------------

// Planner records what apply would do.
type Planner struct{ Steps []string }

func (p *Planner) GetOneTime(_ context.Context, pkg, sku string) (*androidpublisher.OneTimeProduct, error) {
	p.Steps = append(p.Steps, fmt.Sprintf("onetimeproducts.get %s/%s", pkg, sku))
	return nil, errNotFound
}

// ConvertPrices has no rates offline; the plan lists only the prices we set.
func (p *Planner) ConvertPrices(_ context.Context, pkg string, usd *androidpublisher.Money) (*androidpublisher.ConvertRegionPricesResponse, error) {
	p.Steps = append(p.Steps, fmt.Sprintf("convertRegionPrices %s {%s} → every other country", pkg, moneyText(usd)))
	return &androidpublisher.ConvertRegionPricesResponse{}, nil
}

func (p *Planner) PutOneTime(_ context.Context, pkg string, o *androidpublisher.OneTimeProduct, mask string) error {
	prices := ""
	for _, c := range o.PurchaseOptions[0].RegionalPricingAndAvailabilityConfigs {
		prices += fmt.Sprintf(", %s %s", c.RegionCode, moneyText(c.Price))
	}
	p.Steps = append(p.Steps, fmt.Sprintf("onetimeproducts.patch %s/%s (%s) {option %s%s, listing %q}",
		pkg, o.ProductId, mask, o.PurchaseOptions[0].PurchaseOptionId, prices, o.Listings[0].Title))
	return nil
}

func (p *Planner) ActivateOption(_ context.Context, pkg, sku, optionID string) error {
	p.Steps = append(p.Steps, fmt.Sprintf("purchaseOptions.batchUpdateStates %s/%s {activate %s}", pkg, sku, optionID))
	return nil
}

func moneyText(m *androidpublisher.Money) string {
	return fmt.Sprintf("%d.%02d %s", m.Units, m.Nanos/10_000_000, m.CurrencyCode)
}

func (p *Planner) GetSubscription(_ context.Context, pkg, id string) (*androidpublisher.Subscription, error) {
	p.Steps = append(p.Steps, fmt.Sprintf("monetization.subscriptions.get %s/%s", pkg, id))
	return nil, errNotFound
}

func (p *Planner) CreateSubscription(_ context.Context, pkg, id string, s *androidpublisher.Subscription) error {
	bp := s.BasePlans[0]
	p.Steps = append(p.Steps, fmt.Sprintf("monetization.subscriptions.create %s/%s {basePlan %s %s, US %d.%02d USD, other regions %d.%02d USD / %d.%02d EUR, listing %q}",
		pkg, id, bp.BasePlanId, bp.AutoRenewingBasePlanType.BillingPeriodDuration,
		bp.RegionalConfigs[0].Price.Units, bp.RegionalConfigs[0].Price.Nanos/10_000_000,
		bp.OtherRegionsConfig.UsdPrice.Units, bp.OtherRegionsConfig.UsdPrice.Nanos/10_000_000,
		bp.OtherRegionsConfig.EurPrice.Units, bp.OtherRegionsConfig.EurPrice.Nanos/10_000_000,
		s.Listings[0].Title))
	return nil
}

// Plan prints the numbered steps for one app.
func Plan(app catalog.App, pass catalog.Pass, w io.Writer) error {
	p := &Planner{}
	if err := Provision(context.Background(), p, app, pass, io.Discard); err != nil {
		return err
	}
	fmt.Fprintf(w, "Google Play plan for %s (%s):\n", app.Name, app.AndroidPackage)
	for i, s := range p.Steps {
		fmt.Fprintf(w, "%2d. %s\n", i+1, s)
	}
	return nil
}
