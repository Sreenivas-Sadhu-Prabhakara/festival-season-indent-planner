package indent

import (
	"bytes"
	"strings"
	"testing"
)

// A made-up Diwali plan: both windows seven days, growth +10%, a bad season
// 30% under forecast, leftover to clear within eight weeks.
func testPlan(t *testing.T, budget string) *Plan {
	t.Helper()
	p := NewPlan()
	if _, err := p.ApplyPlanInput(PlanInput{Name: "Diwali test", Market: "IN", Currency: "INR",
		LastFrom: "2025-10-18", LastTo: "2025-10-24", ThisFrom: "2026-11-06", ThisTo: "2026-11-12",
		Growth: "10", Budget: budget, Shortfall: "30", ClearWeeks: "8"}); err != nil {
		t.Fatal(err)
	}
	for _, in := range []SKUInput{
		{Code: "GHEE-1L", Name: "Ghee 1 litre", Unit: "pcs", CaseSize: "12", CaseCost: "6,000", LastSold: "100", Weekly: "10", OnHand: "5", OnOrder: "0", Perishable: "no"},
		{Code: "DIYA-12", Name: "Clay diya pack", Unit: "pack", CaseSize: "50", CaseCost: "1000", LastSold: "120", Weekly: "0", OnHand: "10", OnOrder: "0", Perishable: "no"},
		{Code: "SUGAR", Name: "Sugar loose", Unit: "kg", CaseSize: "50", CaseCost: "2250", LastSold: "300", RanOut: true, RanOutOn: "2025-10-21", Weekly: "80", OnHand: "20", OnOrder: "0", Perishable: "no"},
	} {
		if _, err := p.PutSKU(in); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func find(t *testing.T, r Result, code string) Line {
	t.Helper()
	for _, group := range [][]Line{r.Safe, r.Risky, r.Unsized} {
		for _, l := range group {
			if l.Code == code {
				return l
			}
		}
	}
	t.Fatalf("no line %s", code)
	return Line{}
}

// The worked example, checked by hand:
//
//	Ghee:  forecast 100 × 1.1 = 110; need 110 − 5 = 105; ⌈105/12⌉ = 9 cases (108)
//	       bad season ⌊110 × 0.7⌋ = 77; leftover 5 + 108 − 77 = 36; 36 × 7 / 10 = 25.2 → 26 days ≤ 56 → safe
//	Diyas: forecast 132; need 122; sells 0 a week → risky; ⌊122/50⌋ = 2 cases, 22 short
//	Sugar: ran out on day 4 of 7 → 300 × 7 / 4 = 525; forecast 577.5; need 557.5; ⌈557.5/50⌉ = 12 cases
//	       bad 404.25; leftover 20 + 600 − 404.25 = 215.75; × 7 / 80 = 18.9 → 19 days → safe
//	Full indent 9 × 6,000 + 2 × 1,000 + 12 × 2,250 = ₹83,000.
func TestWorkedExampleUncapped(t *testing.T) {
	r := Compute(testPlan(t, ""))
	ghee := find(t, r, "GHEE-1L")
	if ghee.Status != Safe || ghee.Forecast != 110000 || ghee.Need != 105000 || ghee.Proposed != 9 || ghee.Funded != 9 || ghee.Cost != 5400000 {
		t.Errorf("ghee = %+v", ghee)
	}
	if ghee.BadDemand != 77000 || ghee.BadLeftover != 36000 || ghee.ClearDays != 26 || ghee.LimitDays != 56 {
		t.Errorf("ghee bad season = %d %d %d %d", ghee.BadDemand, ghee.BadLeftover, ghee.ClearDays, ghee.LimitDays)
	}
	// 36 units at 6000/12 = ₹500 each = ₹18,000 tied up but clearing.
	if ghee.BadValue != 1800000 {
		t.Errorf("ghee bad value = %d", ghee.BadValue)
	}
	if !strings.Contains(ghee.Rounding, "Rounded up") {
		t.Errorf("ghee rounding = %q", ghee.Rounding)
	}
	diya := find(t, r, "DIYA-12")
	if diya.Status != Risky || diya.Proposed != 2 || diya.Short != 22000 || diya.CoverPct != 83 {
		t.Errorf("diya = %+v", diya)
	}
	if !strings.Contains(diya.Rounding, "Rounded down") {
		t.Errorf("diya rounding = %q", diya.Rounding)
	}
	sugar := find(t, r, "SUGAR")
	if sugar.Status != Safe || !sugar.Censored || sugar.Base != 525000 || sugar.Forecast != 577500 || sugar.Proposed != 12 || sugar.ClearDays != 19 {
		t.Errorf("sugar = %+v", sugar)
	}
	if r.ProposedCost != 8300000 || r.FundedCost != 8300000 || r.Capped || r.HasCash {
		t.Errorf("totals = %+v", r)
	}
	if !strings.Contains(r.Headline, "not capped") {
		t.Errorf("an uncapped indent must say so: %q", r.Headline)
	}
	if len(r.Warnings) != 0 {
		t.Errorf("unexpected warnings %v", r.Warnings)
	}
}

// Every verdict carries the rule it came from.
func TestEveryVerdictHasReasons(t *testing.T) {
	r := Compute(testPlan(t, ""))
	for _, l := range append(append(r.Safe, r.Risky...), r.Unsized...) {
		if len(l.Reasons) == 0 {
			t.Errorf("%s has a bare verdict", l.Code)
		}
	}
	if len(r.Rules) < 4 {
		t.Error("the rules are not stated")
	}
	if !strings.Contains(find(t, r, "SUGAR").Reasons[0].Text, "300 × 7 ÷ 4") {
		t.Error("the ran-out estimate does not show its arithmetic")
	}
}

// Under the cap, repeat-sellers are funded before risky one-offs, and the
// cash is spread so each is covered about equally. ₹60,000 against an ₹81,000
// safe tier: ghee 7 of 9 cases, sugar 8 of 12 (worked independently), ₹60,000
// spent exactly, and nothing left for the diyas.
func TestCashCapFundsRepeatSellersFirst(t *testing.T) {
	r := Compute(testPlan(t, "60,000"))
	ghee, sugar, diya := find(t, r, "GHEE-1L"), find(t, r, "SUGAR"), find(t, r, "DIYA-12")
	if ghee.Funded != 7 || sugar.Funded != 8 || diya.Funded != 0 {
		t.Errorf("funded ghee %d sugar %d diya %d", ghee.Funded, sugar.Funded, diya.Funded)
	}
	if r.FundedCost != 6000000 || r.Left != 0 || !r.Capped || r.CutCost != 2300000 {
		t.Errorf("totals %+v", r)
	}
	if ghee.Cut == "" || sugar.Cut == "" || diya.Cut == "" {
		t.Error("a cut line does not say it was cut")
	}
	if !strings.Contains(r.Headline, "Capped") {
		t.Errorf("headline %q", r.Headline)
	}
	// ₹82,000: the whole safe tier (₹81,000), then one case of diyas.
	r = Compute(testPlan(t, "82000"))
	if find(t, r, "DIYA-12").Funded != 1 || find(t, r, "GHEE-1L").Funded != 9 || r.Left != 0 {
		t.Errorf("at 82,000: %+v", r)
	}
}

func TestCashCapNeverOverspends(t *testing.T) {
	for _, b := range []string{"0", "1", "5999.99", "6000", "33,333.33", "82,999.99", "83000", "1,00,000"} {
		r := Compute(testPlan(t, b))
		budget, _ := ParseMinor(b)
		if r.FundedCost > budget || r.FundedCost+r.Left != budget {
			t.Errorf("budget %s: spent %d left %d", b, r.FundedCost, r.Left)
		}
		// Nothing still short could have been bought with what is left.
		for _, l := range append(r.Safe, r.Risky...) {
			if l.Funded < l.Proposed && l.CaseCost <= r.Left {
				t.Errorf("budget %s: %s left short with %d unspent", b, l.Code, r.Left)
			}
		}
	}
	r := Compute(testPlan(t, "0"))
	if r.FundedCost != 0 || !r.Capped {
		t.Errorf("zero cash: %+v", r)
	}
	r = Compute(testPlan(t, "1,00,000"))
	if r.Capped || r.Left != 1700000 || !strings.Contains(r.Headline, "fits") {
		t.Errorf("ample cash: %q left %d", r.Headline, r.Left)
	}
}

// Trap 22: an amount under one case became nought and read as "none needed".
func TestRiskyRoundedToNothingSaysSo(t *testing.T) {
	p := testPlan(t, "")
	if _, err := p.PutSKU(SKUInput{Code: "RAKHI", Name: "Rakhi card", Unit: "pcs", CaseSize: "100", CaseCost: "500", LastSold: "40", Weekly: "0", OnHand: "0", OnOrder: "0", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	l := find(t, Compute(p), "RAKHI")
	if l.Status != Risky || l.Proposed != 0 || l.Need != 44000 {
		t.Fatalf("rakhi = %+v", l)
	}
	if !strings.Contains(l.Rounding, "because of rounding, not because none is needed") {
		t.Errorf("rounding note = %q", l.Rounding)
	}
}

// Stock on hand and on order are netted before anything is ordered.
func TestStockOnHandAndOnOrderAreNetted(t *testing.T) {
	p := testPlan(t, "")
	if _, err := p.PutSKU(SKUInput{Was: "GHEE-1L", Code: "GHEE-1L", Name: "Ghee 1 litre", Unit: "pcs", CaseSize: "12", CaseCost: "6000", LastSold: "100", Weekly: "10", OnHand: "60", OnOrder: "50", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	l := find(t, Compute(p), "GHEE-1L")
	if l.Need != 0 || l.Proposed != 0 || !strings.Contains(l.Rounding, "already cover") {
		t.Errorf("ghee = %+v", l)
	}
	// Blank stock is not nought: it must be typed.
	_, err := p.PutSKU(SKUInput{Code: "X", Name: "X", Unit: "pcs", CaseSize: "1", CaseCost: "1", LastSold: "1", Weekly: "1", OnHand: "", OnOrder: "0", Perishable: "no"})
	if err == nil || !strings.Contains(err.Error(), "stock on hand") {
		t.Errorf("blank stock on hand accepted: %v", err)
	}
}

// A new item with no history is never silently sized to nought.
func TestNoHistoryIsUnsizedNotZero(t *testing.T) {
	p := testPlan(t, "")
	if _, err := p.PutSKU(SKUInput{Code: "NEW-HAMPER", Name: "Gift hamper", Unit: "pcs", CaseSize: "10", CaseCost: "4000", LastSold: "0", Weekly: "0", OnHand: "0", OnOrder: "0", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	r := Compute(p)
	l := find(t, r, "NEW-HAMPER")
	if l.Status != Unsized || l.Funded != 0 || len(r.Unsized) != 1 {
		t.Errorf("hamper = %+v", l)
	}
	if !strings.Contains(r.Headline, "could not size") {
		t.Errorf("headline hides the unsized item: %q", r.Headline)
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, r); err != nil || !strings.Contains(buf.String(), "NOT SIZED,NEW-HAMPER") {
		t.Errorf("CSV hides the unsized item: %s", buf.String())
	}
	// With an estimate of its own, it is sized — and always risky.
	if _, err := p.PutSKU(SKUInput{Was: "NEW-HAMPER", Code: "NEW-HAMPER", Name: "Gift hamper", Unit: "pcs", CaseSize: "10", CaseCost: "4000", LastSold: "0", OwnEstimate: "30", Weekly: "5", OnHand: "0", OnOrder: "0", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	l = find(t, Compute(p), "NEW-HAMPER")
	if l.Status != Risky || !l.OwnGuess || l.Proposed != 3 {
		t.Errorf("estimated hamper = %+v", l)
	}
	// An estimate is refused for an item with history.
	if _, err := p.PutSKU(SKUInput{Code: "Y", Name: "Y", Unit: "pcs", CaseSize: "1", CaseCost: "1", LastSold: "5", OwnEstimate: "50", Weekly: "1", OnHand: "0", OnOrder: "0", Perishable: "no"}); err == nil {
		t.Error("an own estimate overrode real history")
	}
}

// A repeat-seller that spoils before its leftover sells is risky.
func TestShelfLifeMakesARepeatSellerRisky(t *testing.T) {
	p := testPlan(t, "")
	// Kaju katli: sells 10 kg a week, keeps 21 days. Forecast 44, ⌈44/5⌉ = 9 boxes (45), bad 30.8,
	// leftover 14.2 kg takes 10 days; after a 7-day festival only 14 days of shelf life are left — safe.
	in := SKUInput{Code: "KATLI", Name: "Kaju katli", Unit: "kg", CaseSize: "5", CaseCost: "4500", LastSold: "40", Weekly: "10", OnHand: "0", OnOrder: "0", Perishable: "yes", ShelfLife: "21"}
	if _, err := p.PutSKU(in); err != nil {
		t.Fatal(err)
	}
	l := find(t, Compute(p), "KATLI")
	if l.Status != Safe || l.LimitDays != 14 || l.ClearDays != 10 || !l.ShelfLimited {
		t.Errorf("katli 21 days = %+v", l)
	}
	in.Was, in.ShelfLife = "KATLI", "15" // 8 days left after the festival, 10 needed
	if _, err := p.PutSKU(in); err != nil {
		t.Fatal(err)
	}
	l = find(t, Compute(p), "KATLI")
	if l.Status != Risky || l.LimitDays != 8 || !strings.Contains(l.Reasons[0].Text, "shelf life 15 days") {
		t.Errorf("katli 15 days = %+v", l)
	}
	in.Perishable = ""
	if _, err := p.PutSKU(in); err == nil {
		t.Error("perishable left unanswered was accepted")
	}
}

// A slow seller whose leftover outlasts the clearing limit is risky.
func TestSlowLeftoverIsRisky(t *testing.T) {
	p := testPlan(t, "")
	// Dry-fruit box: forecast 220 = 11 cases of 20 exactly, bad 154, leftover 66, at 2 a week → 66 × 7 / 2 = 231 days.
	if _, err := p.PutSKU(SKUInput{Code: "DRYFRUIT", Name: "Dry fruit box", Unit: "box", CaseSize: "20", CaseCost: "8000", LastSold: "200", Weekly: "2", OnHand: "0", OnOrder: "0", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	l := find(t, Compute(p), "DRYFRUIT")
	if l.Status != Risky || l.Proposed != 11 || !strings.Contains(l.Reasons[0].Text, "231 days") {
		t.Errorf("dry fruit = %+v %v", l, l.Reasons)
	}
}

// Trap 20: one item typed two ways.
func TestCodesMatchIgnoringCaseAndPunctuation(t *testing.T) {
	p := testPlan(t, "")
	_, err := p.PutSKU(SKUInput{Code: "ghee 1l", Name: "Ghee again", Unit: "pcs", CaseSize: "12", CaseCost: "6000", LastSold: "1", Weekly: "1", OnHand: "0", OnOrder: "0", Perishable: "no"})
	if err == nil || !strings.Contains(err.Error(), "GHEE-1L") {
		t.Errorf("look-alike code accepted: %v", err)
	}
	if _, err := p.PutSKU(SKUInput{Code: "GH2", Name: "ghee 1-LITRE", Unit: "pcs", CaseSize: "12", CaseCost: "6000", LastSold: "1", Weekly: "1", OnHand: "0", OnOrder: "0", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	r := Compute(p)
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "GH2") || !strings.Contains(r.Warnings[0], "GHEE-1L") {
		t.Errorf("look-alike names not warned: %v", r.Warnings)
	}
}

// Trap 21 / 24: a value that outlives its context.
func TestRanOutDateOutsideAChangedWindowIsLoud(t *testing.T) {
	p := testPlan(t, "")
	if _, err := p.ApplyPlanInput(PlanInput{Name: "Diwali test", Market: "IN", Currency: "INR",
		LastFrom: "2025-10-22", LastTo: "2025-10-28", ThisFrom: "2026-11-06", ThisTo: "2026-11-15",
		Growth: "10", Shortfall: "30", ClearWeeks: "8"}); err != nil {
		t.Fatal(err)
	}
	r := Compute(p)
	if l := find(t, r, "SUGAR"); l.Status != Unsized || l.Funded != 0 {
		t.Errorf("sugar with a stale ran-out date = %+v", l)
	}
	if len(r.Warnings) == 0 || !strings.Contains(r.Warnings[0], "7 days and this year's is 10 days") {
		t.Errorf("window length change not warned: %v", r.Warnings)
	}
	// Ran-out dates outside the window are refused at entry.
	_, err := p.PutSKU(SKUInput{Code: "Z", Name: "Z", Unit: "pcs", CaseSize: "1", CaseCost: "1", LastSold: "5", RanOut: true, RanOutOn: "2025-11-30", Weekly: "1", OnHand: "0", OnOrder: "0", Perishable: "no"})
	if err == nil {
		t.Error("a ran-out date outside the window was accepted")
	}
}

func TestPlanSettingsGuardrails(t *testing.T) {
	p := testPlan(t, "")
	base := PlanInput{Name: "Diwali test", Market: "IN", Currency: "INR", LastFrom: "2025-10-18", LastTo: "2025-10-24", ThisFrom: "2026-11-06", ThisTo: "2026-11-12", Growth: "5", Shortfall: "30", ClearWeeks: "8"}
	// Changing the currency would relabel every typed cost.
	in := base
	in.Currency = "PHP"
	if _, err := p.ApplyPlanInput(in); err == nil {
		t.Error("currency changed under existing costs")
	}
	// An item with its own growth is named when the plan growth changes.
	if _, err := p.PutSKU(SKUInput{Was: "DIYA-12", Code: "DIYA-12", Name: "Clay diya pack", Unit: "pack", CaseSize: "50", CaseCost: "1000", LastSold: "120", Weekly: "0", OnHand: "10", OnOrder: "0", Growth: "-20", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	own, err := p.ApplyPlanInput(base)
	if err != nil || len(own) != 1 || own[0] != "DIYA-12" {
		t.Errorf("own-growth items = %v, %v", own, err)
	}
	if l := find(t, Compute(p), "DIYA-12"); l.Forecast != 96000 || !l.GrowthOwn {
		t.Errorf("diya own growth: %+v", l)
	}
	for _, bad := range []func(*PlanInput){
		func(i *PlanInput) { i.ThisFrom = "2025-10-20" },
		func(i *PlanInput) { i.LastTo = "2025-10-01" },
		func(i *PlanInput) { i.Growth = "-100" },
		func(i *PlanInput) { i.Shortfall = "100" },
		func(i *PlanInput) { i.ClearWeeks = "0" },
		func(i *PlanInput) { i.Budget = "1,5" },
		func(i *PlanInput) { i.Name = " " },
		func(i *PlanInput) { i.LastTo = "2026-10-24" },
	} {
		in := base
		bad(&in)
		if _, err := p.ApplyPlanInput(in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
}

func TestEmptyAndIncompletePlansAreNotAllClear(t *testing.T) {
	r := Compute(NewPlan())
	if r.Ready || len(r.Missing) != 3 {
		t.Errorf("new plan = %+v", r)
	}
	p := testPlan(t, "")
	p.SKUs = nil
	p.Normalise()
	r = Compute(p)
	if !strings.Contains(r.Headline, "not an all-clear") {
		t.Errorf("empty plan headline %q", r.Headline)
	}
}

func TestCSVEscapesFormulas(t *testing.T) {
	p := testPlan(t, "")
	if _, err := p.PutSKU(SKUInput{Code: "F1", Name: "=HYPERLINK(1)", Unit: "pcs", CaseSize: "1", CaseCost: "1", LastSold: "1", Weekly: "1", OnHand: "0", OnOrder: "0", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, Compute(p)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "'=HYPERLINK(1)") || !strings.HasPrefix(buf.String(), strings.Join(CSVHeader, ",")) {
		t.Errorf("csv = %s", buf.String())
	}
}

func TestRemoveSKU(t *testing.T) {
	p := testPlan(t, "")
	if !p.RemoveSKU("diya 12") || p.RemoveSKU("DIYA-12") || len(p.SKUs) != 2 {
		t.Error("remove by normalised code failed")
	}
}

// What the form shows is what was saved: writing an item back into its form
// and saving it again changes nothing.
func TestInputRoundTrips(t *testing.T) {
	p := testPlan(t, "60,000.50")
	before := Compute(p)
	if _, err := p.ApplyPlanInput(p.Input()); err != nil {
		t.Fatal(err)
	}
	for _, s := range append([]SKU(nil), p.SKUs...) {
		if _, err := p.PutSKU(s.Input()); err != nil {
			t.Fatalf("%s: %v", s.Code, err)
		}
	}
	after := Compute(p)
	if before.Headline != after.Headline || before.FundedCost != after.FundedCost || p.Input().Budget != "60000.50" {
		t.Errorf("round trip changed the plan: %q vs %q", before.Headline, after.Headline)
	}
}

// Review: a festival-only item never sells after the festival, so it is a
// one-off whatever the shortfall setting. At 0% shortfall with an exact case
// fit nothing is "left over", and it used to be called a repeat-seller.
func TestFestivalOnlyItemIsRiskyEvenAtZeroShortfall(t *testing.T) {
	p := testPlan(t, "")
	in := p.Input()
	in.Shortfall = "0"
	if _, err := p.ApplyPlanInput(in); err != nil {
		t.Fatal(err)
	}
	if _, err := p.PutSKU(SKUInput{Code: "RAKHI", Name: "Rakhi set", Unit: "sets", CaseSize: "10", CaseCost: "500",
		LastSold: "100", Weekly: "0", OnHand: "0", OnOrder: "0", Growth: "0", Perishable: "no"}); err != nil {
		t.Fatal(err)
	}
	if l := find(t, Compute(p), "RAKHI"); l.Status != Risky || l.Proposed != 10 {
		t.Errorf("festival-only item at 0%% shortfall = %s, %d cases, %v", l.Status, l.Proposed, l.Reasons)
	}
}

// Review: figures with extra zeros used to wrap the money round int64 (a full
// indent of -₹87 lakh crore) or keep the cash cap busy a case at a time for
// minutes. They are now not sized, loudly, and the rest of the plan is intact.
func TestAbsurdFiguresAreNotSizedInsteadOfOverflowing(t *testing.T) {
	p := testPlan(t, "60,000")
	for _, in := range []SKUInput{
		{Code: "BIG", Name: "Typo in cost", Unit: "pcs", CaseSize: "1", CaseCost: "1,00,00,00,000", LastSold: "999999999", Weekly: "10", OnHand: "0", OnOrder: "0", Growth: "500", Perishable: "no"},
		{Code: "CHEAP", Name: "Typo in sale", Unit: "pcs", CaseSize: "1", CaseCost: "0.01", LastSold: "100000000", Weekly: "10", OnHand: "0", OnOrder: "0", Perishable: "no"},
	} {
		if _, err := p.PutSKU(in); err != nil {
			t.Fatal(err)
		}
	}
	r := Compute(p)
	for _, code := range []string{"BIG", "CHEAP"} {
		if l := find(t, r, code); l.Status != Unsized || !strings.Contains(l.Reasons[len(l.Reasons)-1].Text, "extra zeros") {
			t.Errorf("%s = %s %v", code, l.Status, l.Reasons)
		}
	}
	if r.ProposedCost != 8300000 || r.FundedCost != 6000000 || !strings.Contains(r.Headline, "2 the tool could not size") {
		t.Errorf("totals = %d %d %q", r.ProposedCost, r.FundedCost, r.Headline)
	}
}

// Review: the stock netted off is what is still on the shelf when the festival
// starts, not today's count; the printed rule says so.
func TestNeedRuleNamesStockAtTheFestivalStart(t *testing.T) {
	if r := Compute(testPlan(t, "")); !strings.Contains(r.Rules[1], "when the festival starts") {
		t.Errorf("need rule = %q", r.Rules[1])
	}
}
