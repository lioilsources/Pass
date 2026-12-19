package catalog

import (
	"strings"
	"testing"
)

func introPass() Pass {
	return Pass{LifetimeUSD: 49.99, Intro: &Intro{PriceUSD: 24.99, Ends: "2027-01-31",
		Regional: []RegionalPrice{{Territory: "CZE", Region: "CZ", Currency: "CZK", Amount: 499}}}}
}

func TestIntroDates(t *testing.T) {
	p := introPass()
	if got := p.Intro.FullPriceFrom(); got != "2027-02-01" {
		t.Fatal(got)
	}
	if p.On("2027-01-31").Intro == nil {
		t.Error("the last day still has the introductory price")
	}
	if p.On("2027-02-01").Intro != nil {
		t.Error("the introductory price is over")
	}
	if p.Intro == nil {
		t.Error("On must not change the catalog")
	}
}

func TestValidateIntro(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Pass)
		want   string
	}{
		"ok":         {func(*Pass) {}, ""},
		"above full": {func(p *Pass) { p.Intro.PriceUSD = 49.99 }, "below pass.lifetime_usd"},
		"bad date":   {func(p *Pass) { p.Intro.Ends = "31. 1. 2027" }, "YYYY-MM-DD"},
		"tiers":      {func(p *Pass) { p.LifetimeTiers = testPass().LifetimeTiers }, "cannot both be set"},
		"country":    {func(p *Pass) { p.Intro.Regional[0].Territory = "CZ" }, "territory like CZE"},
		"amount":     {func(p *Pass) { p.Intro.Regional[0].Amount = 0 }, "must be positive"},
		"twice":      {func(p *Pass) { p.Intro.Regional = append(p.Intro.Regional, p.Intro.Regional[0]) }, "duplicate country"},
	} {
		p := introPass()
		tc.change(&p)
		var errs []string
		p.validateIntro(func(f string, _ ...any) { errs = append(errs, f) })
		got := strings.Join(errs, "\n")
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
