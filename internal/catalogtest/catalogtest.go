// Package catalogtest provides catalogs for tests of optional features that
// the shipped catalog does not switch on.
package catalogtest

import "github.com/lioilsources/Pass/internal/catalog"

// Tiered returns the embedded catalog with the four complete-the-set tiers of
// the lifetime Pass (Prompts/01-COMPLETE_THE_SET_PLAN.md §5).
func Tiered() (*catalog.Catalog, error) {
	c, err := catalog.Default()
	if err != nil {
		return nil, err
	}
	c.Pass.Intro = nil // excludes tiers
	c.Pass.LifetimeTiers = []catalog.Tier{
		{MinCreditUSD: 0, PriceUSD: 49.99},
		{MinCreditUSD: 10, PriceUSD: 39.99},
		{MinCreditUSD: 20, PriceUSD: 29.99},
		{MinCreditUSD: 30, PriceUSD: 19.99},
	}
	return c, c.Validate()
}
