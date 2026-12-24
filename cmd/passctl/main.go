// passctl is the operator CLI for Ol1n Pass (docs/CONTRACTS.md §5): it checks
// the catalog and creates the store and RevenueCat products that the catalog
// implies. It runs on the Mac with the keys from the environment; nothing here
// ever deletes a product, and only the intro commands re-price one.
//
//	passctl catalog check|value [--catalog path] [--json]
//	passctl asc products plan|apply --app <slug> [--catalog path]
//	passctl play products plan|apply --app <slug> [--catalog path]
//	passctl rc check|products apply [--catalog path]
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/lioilsources/Pass/internal/asc"
	"github.com/lioilsources/Pass/internal/catalog"
	"github.com/lioilsources/Pass/internal/gplay"
	"github.com/lioilsources/Pass/internal/rcadmin"
)

const usage = `passctl — Ol1n Pass operator CLI

  passctl catalog check                      validate catalog/apps.json
  passctl catalog value                      total unlock value in USD
  passctl asc  products plan  --app <slug>   App Store Connect: what apply would create (no network)
  passctl asc  products apply --app <slug>   App Store Connect: create the missing IAP
  passctl asc  iaps --app <slug>             App Store Connect: list existing IAPs and their US prices (read-only; --json: apps.json products shape)
  passctl asc  intro sync     --app <slug>   App Store Connect: replace the price schedule with the catalog's introductory prices
  passctl asc  review-screenshot --app <slug>
                                             App Store Connect: upload store/review/<slug>.png as the Pass review screenshot (keeps an accepted one)
  passctl play products plan  --app <slug>   Google Play: what apply would create (no network)
  passctl play products apply --app <slug>   Google Play: create the missing one-time product
  passctl play intro sync     --app <slug>   Google Play: put the regional introductory prices on the catalog amounts
  passctl play intro end      --app <slug>   Google Play: raise the Pass to the full price once the introductory price is over
  passctl rc   check                         RevenueCat: products ↔ entitlement all_apps ↔ offering pass
  passctl rc   products apply                RevenueCat: create missing products, attach to all_apps
  passctl rc   key --app <slug> --store ios|android
                                             RevenueCat: the app's public SDK key on stdout (pipe it to gh secret set)

Common flags: --catalog <path> (default catalog/apps.json), --json (catalog commands), --all (asc/play: every app),
--yearly (asc/play products: the yearly subscription too; not on sale yet).
Env: ASC_KEY_ID ASC_ISSUER_ID ASC_PRIVATE_KEY_PATH · GOOGLE_PLAY_SERVICE_ACCOUNT_JSON · RC_SECRET_API_KEY RC_PROJECT_ID
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type common struct {
	catalogPath string
	app         string
	all         bool
	jsonOut     bool
	yearly      bool
	store       string
}

func parse(args []string) (verbs []string, c common, err error) {
	fs := flag.NewFlagSet("passctl", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&c.catalogPath, "catalog", "catalog/apps.json", "path to apps.json")
	fs.StringVar(&c.app, "app", "", "app slug")
	fs.BoolVar(&c.all, "all", false, "every app in the catalog")
	fs.BoolVar(&c.jsonOut, "json", false, "JSON output")
	fs.BoolVar(&c.yearly, "yearly", false, "asc/play products: the yearly subscription too")
	fs.StringVar(&c.store, "store", "", "rc key: ios or android")
	// Allow flags after the verbs: split them out first.
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flagArgs = append(flagArgs, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && a != "--all" && a != "-all" && a != "--json" && a != "-json" && a != "--yearly" && a != "-yearly" {
				flagArgs = append(flagArgs, args[i+1])
				i++
			}
			continue
		}
		verbs = append(verbs, a)
	}
	if err := fs.Parse(flagArgs); err != nil {
		return nil, c, err
	}
	return verbs, c, nil
}

func run(args []string) error {
	verbs, c, err := parse(args)
	if err != nil {
		return err
	}
	if len(verbs) == 0 || verbs[0] == "help" || verbs[0] == "-h" {
		fmt.Print(usage)
		return nil
	}
	cat, err := catalog.Load(c.catalogPath)
	if err != nil && !(verbs[0] == "catalog") {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// What the Pass sells for today: the introductory price drops out after its
	// last day, so anything created later gets the full price.
	var pass catalog.Pass
	if cat != nil {
		pass = cat.Pass.On(time.Now().Format(time.DateOnly))
		// The yearly Pass is not on sale; create it only when asked to.
		if !c.yearly {
			pass.YearlyUSD = 0
		}
	}

	switch strings.Join(verbs, " ") {
	case "catalog check":
		if err != nil {
			return err
		}
		if c.jsonOut {
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": true, "apps": len(cat.Apps), "total_unlock_value_usd": cat.TotalUnlockValueUSD(), "total_listed_value_usd": cat.TotalListedValueUSD()})
		}
		fmt.Printf("ok: %d apps, unlock value today %.2f USD (listed %.2f USD), updated %s\n", len(cat.Apps), cat.TotalUnlockValueUSD(), cat.TotalListedValueUSD(), cat.Updated)
		for _, a := range cat.Apps {
			v := "   —  "
			if a.UnlockValueUSD != nil {
				v = fmt.Sprintf("%6.2f", *a.UnlockValueUSD)
			}
			since := "not yet"
			if a.PassSince != nil {
				since = "since " + *a.PassSince
			}
			fmt.Printf("  %-20s %s USD  %-12s %s%s\n", a.Slug, v, since, a.IOSBundleID, productSummary(a))
		}
		for k, t := range cat.Pass.Tiers() {
			fmt.Printf("  lifetime tier %d: %6.2f USD from credit %6.2f USD (%s / %s)\n", k, t.PriceUSD, t.MinCreditUSD,
				catalog.TierProductIDsFor("<slug>", k).IOS, catalog.TierProductIDsFor("<slug>", k).Android)
		}
		return nil
	case "catalog value":
		if err != nil {
			return err
		}
		if c.jsonOut {
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"total_unlock_value_usd": cat.TotalUnlockValueUSD(), "total_listed_value_usd": cat.TotalListedValueUSD()})
		}
		fmt.Printf("today %.2f USD, listed %.2f USD\n", cat.TotalUnlockValueUSD(), cat.TotalListedValueUSD())
		return nil

	case "asc products plan":
		return forApps(cat, c, func(a catalog.App) error { return asc.Plan(a, pass, os.Stdout) })
	case "asc products apply":
		cl, err := asc.NewFromEnv()
		if err != nil {
			return err
		}
		return forApps(cat, c, func(a catalog.App) error {
			fmt.Printf("== %s (%s)\n", a.Name, a.IOSBundleID)
			return asc.Provision(ctx, asc.Live{C: cl}, a, pass, os.Stdout)
		})

	case "asc intro sync":
		if pass.Intro == nil {
			return fmt.Errorf("there is no introductory price any more")
		}
		cl, err := asc.NewFromEnv()
		if err != nil {
			return err
		}
		return forApps(cat, c, func(a catalog.App) error { return asc.SyncIntro(ctx, asc.Live{C: cl}, a, pass, os.Stdout) })

	case "asc review-screenshot":
		cl, err := asc.NewFromEnv()
		if err != nil {
			return err
		}
		live := asc.Live{C: cl}
		return forApps(cat, c, func(a catalog.App) error {
			file := filepath.Join("store", "review", a.Slug+".png")
			png, err := os.ReadFile(file)
			if errors.Is(err, fs.ErrNotExist) {
				fmt.Printf("== %s: no %s, skipped\n", a.Slug, file)
				return nil
			}
			if err != nil {
				return err
			}
			appID, err := live.FindApp(ctx, a.IOSBundleID)
			if err != nil {
				return err
			}
			iap, err := live.FindIAP(ctx, appID, catalog.ProductIDsFor(a.Slug).IOSLifetime)
			if err != nil {
				return fmt.Errorf("%s: Pass product: %w", a.Slug, err)
			}
			state, err := live.UploadReviewScreenshot(ctx, iap.ID, file, png)
			if err != nil {
				return fmt.Errorf("%s: %w", a.Slug, err)
			}
			fmt.Printf("== %s: review screenshot %s\n", a.Slug, state)
			return nil
		})

	case "asc iaps":
		cl, err := asc.NewFromEnv()
		if err != nil {
			return err
		}
		live := asc.Live{C: cl}
		return forApps(cat, c, func(a catalog.App) error {
			id, err := live.FindApp(ctx, a.IOSBundleID)
			if err != nil {
				fmt.Printf("== %s: %v\n", a.Slug, err)
				return nil
			}
			iaps, err := live.ListIAPs(ctx, id)
			if err != nil {
				return err
			}
			if c.jsonOut {
				// The shape of apps.json apps[].products, ready to paste.
				ps := []catalog.Product{}
				for _, i := range iaps {
					if i.Type == "NON_CONSUMABLE" && !strings.HasPrefix(i.ProductID, "com.ol1n.pass.") {
						ps = append(ps, i.CatalogProduct())
					}
				}
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(map[string]any{"slug": a.Slug, "unlock_value_usd": asc.UnlockValueUSD(iaps), "products": ps})
			}
			fmt.Printf("== %s: unlock value %.2f USD from %d IAPs\n", a.Slug, asc.UnlockValueUSD(iaps), len(iaps))
			for _, i := range iaps {
				price := "no USD price"
				if i.Priced {
					price = fmt.Sprintf("%.2f USD", i.PriceUSD)
				}
				fmt.Printf("  %-44s %-16s %-24s %s  %s\n", i.ProductID, i.Type, i.State, price, i.Name)
			}
			return nil
		})

	case "play products plan":
		return forApps(cat, c, func(a catalog.App) error { return gplay.Plan(a, pass, os.Stdout) })
	case "play products apply":
		cl, err := gplay.NewFromEnv(ctx)
		if err != nil {
			return err
		}
		return forApps(cat, c, func(a catalog.App) error {
			fmt.Printf("== %s (%s)\n", a.Name, a.AndroidPackage)
			return gplay.Provision(ctx, cl, a, pass, os.Stdout)
		})

	case "play intro sync":
		if pass.Intro == nil {
			return fmt.Errorf("there is no introductory price any more")
		}
		cl, err := gplay.NewFromEnv(ctx)
		if err != nil {
			return err
		}
		return forApps(cat, c, func(a catalog.App) error { return gplay.SyncIntro(ctx, cl, a, *pass.Intro, os.Stdout) })

	case "play intro end":
		if pass.Intro != nil {
			return fmt.Errorf("the introductory price runs through %s; run this on %s or later", pass.Intro.Ends, pass.Intro.FullPriceFrom())
		}
		cl, err := gplay.NewFromEnv(ctx)
		if err != nil {
			return err
		}
		return forApps(cat, c, func(a catalog.App) error { return gplay.EndIntro(ctx, cl, a, cat.Pass, os.Stdout) })

	case "rc check":
		cl, err := rcadmin.NewFromEnv()
		if err != nil {
			return err
		}
		rep, err := rcadmin.Check(ctx, cl, cat, os.Stdout)
		if err != nil {
			return err
		}
		if !rep.OK {
			return fmt.Errorf("RevenueCat configuration incomplete: %d apps missing, %d products missing, %d unattached, %d not in offering",
				len(rep.MissingApps), len(rep.MissingProducts), len(rep.Unattached), len(rep.NotInOffering))
		}
		fmt.Println("ok: every Pass product exists, is attached to all_apps and is in offering pass")
		return nil
	case "rc key":
		a := cat.Find(c.app)
		if a == nil {
			return fmt.Errorf("rc key: unknown app %q (--app <slug>)", c.app)
		}
		store, id := "", ""
		switch c.store {
		case "ios":
			store, id = "app_store", a.IOSBundleID
		case "android":
			store, id = "play_store", a.AndroidPackage
		default:
			return fmt.Errorf("rc key: --store ios|android")
		}
		cl, err := rcadmin.NewFromEnv()
		if err != nil {
			return err
		}
		key, err := rcadmin.SDKKey(ctx, cl, store, id)
		if err != nil {
			return err
		}
		// No newline: gh secret set stores stdin as is.
		fmt.Print(key)
		return nil
	case "rc products apply":
		cl, err := rcadmin.NewFromEnv()
		if err != nil {
			return err
		}
		return rcadmin.Apply(ctx, cl, cat, os.Stdout)
	}
	fmt.Print(usage)
	return fmt.Errorf("unknown command %q", strings.Join(verbs, " "))
}

func forApps(cat *catalog.Catalog, c common, fn func(catalog.App) error) error {
	switch {
	case c.all:
		for _, a := range cat.Apps {
			if err := fn(a); err != nil {
				return fmt.Errorf("%s: %w", a.Slug, err)
			}
		}
		return nil
	case c.app != "":
		a := cat.Find(c.app)
		if a == nil {
			return fmt.Errorf("unknown app %q (slugs: %s)", c.app, slugs(cat))
		}
		return fn(*a)
	default:
		return fmt.Errorf("--app <slug> or --all is required (slugs: %s)", slugs(cat))
	}
}

// productSummary describes an app's products for `catalog check`: counts by
// kind, unverified Play IDs, and whether the value check was exact.
func productSummary(a catalog.App) string {
	if len(a.Products) == 0 {
		return ""
	}
	var single, bundle, unverified int
	for _, p := range a.Products {
		if p.Kind == catalog.KindSingle {
			single++
		} else {
			bundle++
		}
		if !p.AndroidVerified() {
			unverified++
		}
	}
	low, high, exact := a.ValueRangeCents()
	value := "value = approved singles " + catalog.USD(low)
	if !exact {
		value = fmt.Sprintf("value within %s–%s (approval not in catalog)", catalog.USD(low), catalog.USD(high))
	}
	return fmt.Sprintf("  [%d single, %d all_bundle, %d Play IDs unverified; %s]", single, bundle, unverified, value)
}

func slugs(cat *catalog.Catalog) string {
	var s []string
	for _, a := range cat.Apps {
		s = append(s, a.Slug)
	}
	return strings.Join(s, ", ")
}
