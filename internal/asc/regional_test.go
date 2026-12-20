package asc

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lioilsources/Pass/internal/catalog"
)

// Amounts the store does not offer are all reported at once, with the nearest
// ones it does offer, also when those are on a later page.
func TestMissingRegionalPricePoints(t *testing.T) {
	pages := map[string][2]string{
		"USA": {"19.99", "49.99"}, "CZE": {"499.0", "549.0"},
		"GBR": {"14.99", "15.99"}, "JPN": {"3200", "3300"},
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/territories" {
			w.Write([]byte(`{"data":[{"type":"territories","id":"CZE","attributes":{"currency":"CZK"}},{"type":"territories","id":"GBR","attributes":{"currency":"GBP"}},{"type":"territories","id":"JPN","attributes":{"currency":"JPY"}},{"type":"territories","id":"UKR","attributes":{"currency":"USD"}}]}`))
			return
		}
		q := r.URL.Query()
		terr := q.Get("filter[territory]")
		price, next := pages[terr][0], `,"links":{"next":"`+srv.URL+r.URL.Path+`?cursor=2&filter%5Bterritory%5D=`+terr+`"}`
		if q.Get("cursor") != "" {
			price, next = pages[terr][1], ""
		}
		w.Write([]byte(`{"data":[{"type":"inAppPurchasePricePoints","id":"` + terr + price + `","attributes":{"customerPrice":"` + price + `"}}]` + next + `}`))
	}))
	defer srv.Close()
	pemBytes, _ := testKeyPEM(t)
	c, err := New("K", "I", pemBytes)
	if err != nil {
		t.Fatal(err)
	}
	c.BaseURL = srv.URL

	intro := &catalog.Intro{PriceUSD: 19.99, Ends: "2027-01-31", Regional: []catalog.RegionalPrice{
		{Territory: "CZE", Currency: "CZK", Amount: 499}, {Territory: "GBR", Currency: "GBP", Amount: 15.49}, {Territory: "JPN", Currency: "JPY", Amount: 3249}}}
	var out bytes.Buffer
	_, err = lifetimePrices(context.Background(), Live{C: c}, &out, "IAP1", 49.99, intro)
	if err == nil {
		t.Fatal("missing price points accepted")
	}
	for _, want := range []string{"GBR: asc: no price point for 15.49 among 2; nearest: 14.99, 15.99", "JPN: asc: no price point for 3249.00 among 2; nearest: 3200.00, 3300.00"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "CZE") {
		t.Errorf("CZE has the price: %v", err)
	}

	// 899 UAH must not become 899 USD where the App Store sells in dollars.
	intro.Regional = append(intro.Regional[:1:1], catalog.RegionalPrice{Territory: "UKR", Currency: "UAH", Amount: 899})
	prices, err := lifetimePrices(context.Background(), Live{C: c}, &out, "IAP1", 49.99, intro)
	if err != nil || len(prices) != 3 || prices[1].PricePointID != "USA49.99" || prices[2].PricePointID != "CZE499.0" {
		t.Fatalf("%+v %v", prices, err)
	}
	if !strings.Contains(out.String(), "UKR: the App Store sells in USD, not UAH") {
		t.Errorf("skipped country not reported: %q", out.String())
	}

	intro.Regional = []catalog.RegionalPrice{{Territory: "XXX", Currency: "EUR", Amount: 1}}
	if _, err := lifetimePrices(context.Background(), Live{C: c}, &out, "IAP1", 49.99, intro); err == nil {
		t.Error("a territory without a known currency was accepted")
	}
}
