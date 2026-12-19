package asc

import (
	"bytes"
	"strings"
	"testing"

	"github.com/lioilsources/Pass/internal/catalogtest"
)

func TestPlanWithoutYearlyPrice(t *testing.T) {
	cat, err := catalogtest.Tiered()
	if err != nil {
		t.Fatal(err)
	}
	pass := cat.Pass
	pass.YearlyUSD = 0
	var out bytes.Buffer
	if err := Plan(*cat.Find("kirian"), pass, &out); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); strings.Contains(strings.ToLower(s), "subscription") || !strings.Contains(s, "com.ol1n.pass.lifetime.kirian") {
		t.Fatalf("want the lifetime product only, got\n%s", s)
	}
}
