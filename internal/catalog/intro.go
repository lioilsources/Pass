package catalog

import (
	"regexp"
	"time"
)

// Intro is the introductory price of the lifetime Pass: what it sells for from
// launch until Ends. Afterwards lifetime_usd applies. The Pass was never sold
// at lifetime_usd before, so the price is always presented as introductory
// ("then $49.99"), never as a discount from a previous price.
type Intro struct {
	PriceUSD float64         `json:"price_usd"`
	Regional []RegionalPrice `json:"regional,omitempty"`
	// Ends is the last day of the introductory price, YYYY-MM-DD.
	Ends string `json:"ends"`
}

// RegionalPrice overrides the price converted from USD in one country.
type RegionalPrice struct {
	Territory string  `json:"territory"` // App Store, ISO 3166-1 alpha-3: CZE
	Region    string  `json:"region"`    // Google Play, ISO 3166-1 alpha-2: CZ
	Currency  string  `json:"currency"`  // ISO 4217: CZK
	Amount    float64 `json:"amount"`
}

// FullPriceFrom is the first day of the full price, the day after Ends.
func (i Intro) FullPriceFrom() string {
	d, err := time.Parse(time.DateOnly, i.Ends)
	if err != nil {
		return ""
	}
	return d.AddDate(0, 0, 1).Format(time.DateOnly)
}

// On returns the Pass as it sells on day (YYYY-MM-DD): the introductory price
// is dropped once it is over, so products created later get the full price.
func (p Pass) On(day string) Pass {
	if p.Intro != nil && day > p.Intro.Ends {
		p.Intro = nil
	}
	return p
}

var (
	territoryRe = regexp.MustCompile(`^[A-Z]{3}$`)
	regionRe    = regexp.MustCompile(`^[A-Z]{2}$`)
)

func (p Pass) validateIntro(add func(string, ...any)) {
	i := p.Intro
	if i == nil {
		return
	}
	if Cents(i.PriceUSD) <= 0 || Cents(i.PriceUSD) >= Cents(p.LifetimeUSD) {
		add("pass.intro.price_usd must be positive and below pass.lifetime_usd")
	}
	if i.FullPriceFrom() == "" {
		add("pass.intro.ends %q must be YYYY-MM-DD", i.Ends)
	}
	if len(p.LifetimeTiers) > 0 {
		add("pass.intro and pass.lifetime_tiers cannot both be set: a credited tier could cost more than the introductory price")
	}
	seen := map[string]bool{}
	for k, r := range i.Regional {
		if !territoryRe.MatchString(r.Territory) || !regionRe.MatchString(r.Region) || !territoryRe.MatchString(r.Currency) {
			add("pass.intro.regional[%d]: need territory like CZE, region like CZ and currency like CZK", k)
		}
		if r.Amount <= 0 {
			add("pass.intro.regional[%d].amount must be positive", k)
		}
		if seen[r.Territory] || seen[r.Region] {
			add("pass.intro.regional[%d]: duplicate country", k)
		}
		seen[r.Territory], seen[r.Region] = true, true
	}
}
