package rcadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lioilsources/Pass/internal/catalog"
	"github.com/lioilsources/Pass/internal/catalogtest"
)

func TestExpectedProducts(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	exp := ExpectedProducts(cat)
	// 4 base products + an App Store and a Play product per tier above 0.
	if len(exp) != (4+2*3)*len(cat.Apps) {
		t.Fatal(len(exp))
	}
	if exp[3].StoreIdentifier != "pass_yearly:yearly" || exp[3].Store != "play_store" {
		t.Fatalf("%+v", exp[3])
	}
	if e := exp[8]; e.StoreIdentifier != "com.ol1n.pass.lifetime."+cat.Apps[0].Slug+".s3" || e.Type != "one_time" || e.Package != "lifetime_s3" {
		t.Fatalf("%+v", e)
	}
	if e := exp[9]; e.StoreIdentifier != "pass_lifetime_s3" || e.Store != "play_store" || e.Package != "lifetime_s3" {
		t.Fatalf("%+v", e)
	}

	// Without tiers: today's four products per app.
	cat.Pass.LifetimeTiers = nil
	if n := len(ExpectedProducts(cat)); n != 4*len(cat.Apps) {
		t.Fatal(n)
	}
}

func TestCheckAndApply(t *testing.T) {
	cat, _ := catalogtest.Tiered()
	cat.Apps = []catalog.App{*cat.Find("kirian")} // kirian only, wherever it sits in the catalog
	products := []Product{
		{ID: "p1", StoreIdentifier: "com.ol1n.pass.lifetime.kirian", Type: "one_time", AppID: "ios1"},
	}
	attached := []string{}
	var created []map[string]any
	mux := http.NewServeMux()
	page := func(w http.ResponseWriter, items any) {
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
	mux.HandleFunc("GET /v2/projects/proj/apps", func(w http.ResponseWriter, r *http.Request) {
		page(w, []map[string]any{
			{"id": "ios1", "name": "Kirian iOS", "type": "app_store", "app_store": map[string]any{"bundle_id": "com.ol1n.kiran"}},
			{"id": "and1", "name": "Kirian Android", "type": "play_store", "play_store": map[string]any{"package_name": "com.ab.kiran"}},
		})
	})
	mux.HandleFunc("GET /v2/projects/proj/products", func(w http.ResponseWriter, r *http.Request) { page(w, products) })
	mux.HandleFunc("POST /v2/projects/proj/products", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		created = append(created, body)
		p := Product{ID: "new" + body["store_identifier"].(string), StoreIdentifier: body["store_identifier"].(string), AppID: body["app_id"].(string)}
		products = append(products, p)
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(p)
	})
	mux.HandleFunc("GET /v2/projects/proj/entitlements", func(w http.ResponseWriter, r *http.Request) {
		page(w, []Entitlement{{ID: "e1", LookupKey: "all_apps"}})
	})
	mux.HandleFunc("GET /v2/projects/proj/entitlements/e1/products", func(w http.ResponseWriter, r *http.Request) {
		var ps []Product
		for _, id := range attached {
			ps = append(ps, Product{ID: id})
		}
		page(w, ps)
	})
	mux.HandleFunc("POST /v2/projects/proj/entitlements/e1/actions/attach_products", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ProductIDs []string `json:"product_ids"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		attached = append(attached, body.ProductIDs...)
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("GET /v2/projects/proj/offerings", func(w http.ResponseWriter, r *http.Request) {
		page(w, []Offering{{ID: "o1", LookupKey: "pass"}})
	})
	mux.HandleFunc("GET /v2/projects/proj/offerings/o1/packages", func(w http.ResponseWriter, r *http.Request) {
		// The embedded list is a truncated first page: Check must not trust it.
		w.Write([]byte(`{"items":[{"id":"pk1","lookup_key":"$rc_lifetime","products":{"items":[]}}]}`))
	})
	mux.HandleFunc("GET /v2/projects/proj/packages/pk1/products", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("starting_after") == "" {
			w.Write([]byte(`{"items":[{"product":{"id":"other"}}],"next_page":"/v2/projects/proj/packages/pk1/products?starting_after=other"}`))
			return
		}
		w.Write([]byte(`{"items":[{"product":{"id":"p1"}}]}`))
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk" {
			w.WriteHeader(401)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/v2", SecretKey: "sk", ProjectID: "proj", HTTP: srv.Client()}
	var out bytes.Buffer
	rep, err := Check(context.Background(), c, cat, &out)
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK || len(rep.MissingProducts) != 9 || len(rep.Unattached) != 1 {
		t.Fatalf("%+v\n%s", rep, out.String())
	}
	if !strings.Contains(out.String(), "pass_yearly:yearly") {
		t.Fatal(out.String())
	}

	out.Reset()
	if err := Apply(context.Background(), c, cat, &out); err != nil {
		t.Fatal(err)
	}
	if len(created) != 9 {
		t.Fatalf("created %d", len(created))
	}
	if created[0]["app_id"] != "ios1" || created[0]["type"] != "subscription" {
		t.Fatalf("%v", created[0])
	}
	if len(attached) != 10 {
		t.Fatalf("attached %v", attached)
	}
	if !strings.Contains(out.String(), "not in offering") || !strings.Contains(out.String(), "lifetime_s3") {
		t.Fatal(out.String())
	}
	rep, _ = Check(context.Background(), c, cat, &out)
	// 9 created minus the 2 yearly ones: no $rc_annual package, so not on sale yet.
	if len(rep.MissingProducts) != 0 || len(rep.Unattached) != 0 || len(rep.NotInOffering) != 7 {
		t.Fatalf("%+v", rep)
	}

	// An app without any RevenueCat app has not integrated the Pass: listed, not an error.
	other := cat.Apps[0]
	other.Slug, other.IOSBundleID, other.AndroidPackage = "other", "com.ol1n.other", "com.ol1n.other"
	cat.Apps = append(cat.Apps, other)
	out.Reset()
	rep, _ = Check(context.Background(), c, cat, &out)
	if len(rep.MissingApps) != 0 || !strings.Contains(out.String(), "without the Pass (no RevenueCat app): other") {
		t.Fatalf("%+v\n%s", rep, out.String())
	}
}

func TestSDKKey(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/projects/proj/apps", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[
			{"id":"ios1","type":"app_store","app_store":{"bundle_id":"com.ol1n.kaceny"}},
			{"id":"and1","type":"play_store","play_store":{"package_name":"com.ol1n.kaceny"}}]}`))
	})
	mux.HandleFunc("GET /v2/projects/proj/apps/and1/public_api_keys", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[
			{"id":"k0","key":"goog_test","environment":"test"},
			{"id":"k1","key":"goog_prod","environment":"production"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL + "/v2", SecretKey: "sk", ProjectID: "proj", HTTP: srv.Client()}

	key, err := SDKKey(context.Background(), c, "play_store", "com.ol1n.kaceny")
	if err != nil || key != "goog_prod" {
		t.Fatalf("SDKKey = %q, %v; want the production key", key, err)
	}
	if _, err := SDKKey(context.Background(), c, "app_store", "com.ol1n.missing"); err == nil {
		t.Fatal("an app missing in RevenueCat must be an error")
	}
}
