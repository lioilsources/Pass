package asc

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/lioilsources/Pass/internal/catalog"
)

func introPass(t *testing.T) (catalog.App, catalog.Pass) {
	t.Helper()
	cat, err := catalog.Default()
	if err != nil {
		t.Fatal(err)
	}
	cat.Pass.Intro = &catalog.Intro{PriceUSD: 24.99, Ends: "2027-01-31",
		Regional: []catalog.RegionalPrice{{Territory: "CZE", Region: "CZ", Currency: "CZK", Amount: 499}}}
	return *cat.Find("kirian"), cat.Pass
}

func TestProvisionIntroSchedule(t *testing.T) {
	app, pass := introPass(t)
	m := &memAPI{Planner: &Planner{}, iaps: map[string]Resource{}, priced: map[string]bool{}}
	var out bytes.Buffer
	if err := Provision(context.Background(), m, app, pass, &out); err != nil {
		t.Fatal(err)
	}
	id := "com.ol1n.pass.lifetime.kirian "
	if got, want := strings.Join(m.pricing, "|"), id+"24.99|"+id+"49.99|"+id+"499.00"; got != want {
		t.Fatalf("pricing %s, want %s", got, want)
	}
	want := []SchedulePrice{
		{PricePointID: "pp", End: "2027-02-01"},
		{PricePointID: "pp", Start: "2027-02-01"},
		{PricePointID: "pp", End: "2027-02-01"},
	}
	if !reflect.DeepEqual(m.schedule, want) {
		t.Fatalf("schedule %+v", m.schedule)
	}

	// Once it is over, a new product starts on the full price.
	m = &memAPI{Planner: &Planner{}, iaps: map[string]Resource{}, priced: map[string]bool{}}
	if err := Provision(context.Background(), m, app, pass.On("2027-02-01"), &out); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(m.pricing, "|"); got != id+"49.99" {
		t.Fatalf("pricing after the end: %s", got)
	}
}

func TestPlanShowsIntro(t *testing.T) {
	app, pass := introPass(t)
	var out bytes.Buffer
	if err := Plan(app, pass, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"introductory price 24.99 USD through 2027-01-31, CZE 499.00 CZK",
		"<price-point USA 24.99> until 2027-02-01, <price-point USA 49.99> from 2027-02-01, <price-point CZE 499.00> until 2027-02-01",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plan missing %q in\n%s", want, out.String())
		}
	}
}

// The request carries every price with its dates, open ends as null.
func TestLivePriceScheduleBody(t *testing.T) {
	var body struct {
		Data struct {
			Relationships struct {
				ManualPrices struct {
					Data []struct{ ID string }
				}
			}
		}
		Included []struct {
			ID         string
			Attributes map[string]any
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"data":{"type":"inAppPurchasePriceSchedules","id":"S1"}}`))
	}))
	defer srv.Close()
	pemBytes, _ := testKeyPEM(t)
	c, err := New("K", "I", pemBytes)
	if err != nil {
		t.Fatal(err)
	}
	c.BaseURL = srv.URL
	if err := (Live{C: c}).CreateIAPPriceSchedule(context.Background(), "IAP1", BaseTerritory,
		[]SchedulePrice{{PricePointID: "A", End: "2027-02-01"}, {PricePointID: "B", Start: "2027-02-01"}}); err != nil {
		t.Fatal(err)
	}
	if len(body.Included) != 2 || len(body.Data.Relationships.ManualPrices.Data) != 2 {
		t.Fatalf("%+v", body)
	}
	for i, want := range []map[string]any{{"startDate": nil, "endDate": "2027-02-01"}, {"startDate": "2027-02-01", "endDate": nil}} {
		if !reflect.DeepEqual(body.Included[i].Attributes, want) || body.Included[i].ID != body.Data.Relationships.ManualPrices.Data[i].ID {
			t.Errorf("price %d: %+v", i, body.Included[i])
		}
	}
}
