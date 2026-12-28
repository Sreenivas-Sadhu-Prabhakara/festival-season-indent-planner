package indent

import (
	"fmt"
	"sort"
)

// The three things an item can be on the indent.
const (
	Safe    = "safe"    // a repeat-seller: leftover goes back into normal trade
	Risky   = "risky"   // a one-off: leftover is dead stock until next year
	Unsized = "unsized" // the tool could not size it and bought nothing
)

// Reason is one line of why an item is where it is. Every verdict carries
// its reasons; there is no bare "safe".
type Reason struct {
	Kind string `json:"kind"` // "risk", "ok", "info" or "error"
	Text string `json:"text"`
}

// Line is one item's worked indent. Every figure that led to the order is
// here, so the screen and the CSV can show the arithmetic.
type Line struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Unit      string   `json:"unit"`
	Status    string   `json:"status"`
	Reasons   []Reason `json:"reasons"`
	LastSold  Qty      `json:"lastSold"`
	Censored  bool     `json:"censored"`
	OwnGuess  bool     `json:"ownGuess"`
	Base      Qty      `json:"base"` // last year's demand after the ran-out estimate
	GrowthBP  int64    `json:"growthBP"`
	GrowthOwn bool     `json:"growthOwn"`
	Forecast  Qty      `json:"forecast"`
	OnHand    Qty      `json:"onHand"`
	OnOrder   Qty      `json:"onOrder"`
	Weekly    Qty      `json:"weekly"`
	Need      Qty      `json:"need"`
	CaseSize  Qty      `json:"caseSize"`
	CaseCost  Minor    `json:"caseCost"`
	// Proposed is whole cases before the cash cap; Funded is after it.
	Proposed     int64  `json:"proposed"`
	ProposedCost Minor  `json:"proposedCost"`
	Funded       int64  `json:"funded"`
	Units        Qty    `json:"units"`
	Cost         Minor  `json:"cost"`
	Rounding     string `json:"rounding"`
	Cut          string `json:"cut"`
	// Short is how far the funded indent plus stock falls below the forecast.
	Short Qty `json:"short"`
	// CoverPct is stock plus indent as a share of forecast, rounded down so
	// a shortfall never reads as 100%. -1 when there is no forecast.
	CoverPct int `json:"coverPct"`
	// What a bad season leaves behind with this indent, and how long it takes
	// to sell at the normal weekly rate (-1: it never sells).
	BadDemand    Qty   `json:"badDemand"`
	BadLeftover  Qty   `json:"badLeftover"`
	BadValue     Minor `json:"badValue"`
	ClearDays    int   `json:"clearDays"`
	LimitDays    int   `json:"limitDays"`
	ShelfLimited bool  `json:"shelfLimited"`
}

// Result is the whole indent.
type Result struct {
	Ready    bool     `json:"ready"`
	Missing  []string `json:"missing"`
	Currency Currency `json:"currency"`
	Headline string   `json:"headline"`
	Capped   bool     `json:"capped"`
	HasCash  bool     `json:"hasCash"`
	Budget   Minor    `json:"budget"`
	Left     Minor    `json:"left"`
	// ProposedCost is the full indent; FundedCost what the cash allows.
	ProposedCost Minor    `json:"proposedCost"`
	FundedCost   Minor    `json:"fundedCost"`
	CutCost      Minor    `json:"cutCost"`
	SafeCost     Minor    `json:"safeCost"`
	RiskyCost    Minor    `json:"riskyCost"`
	RiskyBad     Minor    `json:"riskyBad"` // dead stock at cost if a bad season comes, risky items
	SafeBad      Minor    `json:"safeBad"`  // cash tied in leftover that does clear, safe items
	Safe         []Line   `json:"safe"`
	Risky        []Line   `json:"risky"`
	Unsized      []Line   `json:"unsized"`
	Warnings     []string `json:"warnings"`
	Rules        []string `json:"rules"`
}

func clamp0(q Qty) Qty {
	if q < 0 {
		return 0
	}
	return q
}

// valueAt prices a quantity at the item's per-unit cost (case cost over case
// size), rounded to the nearest paisa or centavo, a half going up.
func valueAt(q Qty, l *Line) Minor {
	return Minor(mulDiv(int64(q), int64(l.CaseCost), int64(l.CaseSize), halfUp))
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func days(n int) string { return plural(n, "day") }

func cases(n int64) string { return plural(int(n), "case") }

// Compute sizes the plan. It changes nothing in the plan.
func Compute(p *Plan) Result {
	cur := p.Currency
	res := Result{Currency: cur, Safe: []Line{}, Risky: []Line{}, Unsized: []Line{}, Warnings: []string{}, Missing: p.Missing()}
	if len(res.Missing) > 0 {
		res.Headline = "The plan is not complete, so nothing has been sized."
		return res
	}
	res.Ready = true
	lastDays := daysInclusive(p.LastFrom, p.LastTo)
	thisDays := daysInclusive(p.ThisFrom, p.ThisTo)
	res.Rules = []string{
		fmt.Sprintf("Forecast = last year's sale in the %d-day window, × (1 + growth), rounded up to the next thousandth of a unit.", lastDays),
		"Need = forecast − the stock you will still hold when the festival starts − already on order, never below nought.",
		fmt.Sprintf("Repeat-seller (safe): sold last festival, sells in a normal week, and if the season comes in %s under forecast the leftover sells off at the normal weekly rate within %d weeks (or before it spoils, if sooner). Anything else is a risky one-off.", FormatPercent(p.ShortfallBP), p.ClearWeeks),
		"Safe items are rounded up to whole cases; risky ones are rounded down, never up.",
		"Under a cash limit, repeat-sellers are funded first, one case at a time to whichever is least covered, then risky one-offs the same way with what is left.",
	}
	if lastDays != thisDays {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Last year's window is %s and this year's is %s. The tool does not scale for the difference — festival sales are not spread evenly across the days — so put it into the growth figure if you expect it to matter.", days(lastDays), days(thisDays)))
	}

	lines := make([]*Line, 0, len(p.SKUs))
	for _, s := range p.SKUs {
		l := sizeOne(p, s, lastDays, thisDays)
		lines = append(lines, &l)
	}

	// The cash cap.
	var safe, risky []*Line
	for _, l := range lines {
		switch l.Status {
		case Safe:
			safe = append(safe, l)
		case Risky:
			risky = append(risky, l)
		}
		res.ProposedCost += l.ProposedCost
	}
	if p.Budget == nil {
		for _, l := range lines {
			l.Funded = l.Proposed
		}
	} else {
		res.HasCash, res.Budget = true, *p.Budget
		left := fill(safe, int64(*p.Budget))
		left = fill(risky, left)
		res.Left = Minor(left)
	}

	for _, l := range lines {
		finish(l, cur)
		res.FundedCost += l.Cost
		switch l.Status {
		case Safe:
			res.SafeCost += l.Cost
			res.SafeBad += l.BadValue
			res.Safe = append(res.Safe, *l)
		case Risky:
			res.RiskyCost += l.Cost
			res.RiskyBad += l.BadValue
			res.Risky = append(res.Risky, *l)
		default:
			res.Unsized = append(res.Unsized, *l)
		}
	}
	res.CutCost = res.ProposedCost - res.FundedCost
	res.Capped = res.HasCash && res.CutCost > 0
	res.Warnings = append(res.Warnings, lookAlikes(p)...)
	res.Headline = headline(&res, len(lines))
	return res
}

// sizeOne works out one item up to the proposed cases; the cash cap and the
// final leftover come later.
func sizeOne(p *Plan, s SKU, lastDays, thisDays int) Line {
	cur := p.Currency
	l := Line{Code: s.Code, Name: s.Name, Unit: s.Unit, LastSold: s.LastSold, OnHand: s.OnHand, OnOrder: s.OnOrder, Weekly: s.Weekly,
		CaseSize: s.CaseSize, CaseCost: s.CaseCost, Reasons: []Reason{}, CoverPct: -1, ClearDays: 0}
	add := func(kind, format string, args ...any) {
		l.Reasons = append(l.Reasons, Reason{Kind: kind, Text: fmt.Sprintf(format, args...)})
	}
	u := " " + s.Unit

	// Last year's demand.
	switch {
	case s.LastSold > 0 && s.RanOutOn != "":
		if s.RanOutOn < p.LastFrom || s.RanOutOn > p.LastTo {
			l.Status = Unsized
			add("error", "It is recorded as running out on %s, which is outside last year's window as it now stands (%s to %s). Correct the ran-out date or the window; the tool will not guess which is wrong.", s.RanOutOn, p.LastFrom, p.LastTo)
			return l
		}
		onShelf := daysInclusive(p.LastFrom, s.RanOutOn)
		l.Base = Qty(mulDiv(int64(s.LastSold), int64(lastDays), int64(onShelf), up))
		l.Censored = onShelf < lastDays
		if l.Censored {
			add("info", "Ran out on %s, day %d of %d. The %s sold is what was on the shelf, not what customers wanted. Estimated at the same pace for the whole window: %s × %d ÷ %d = %s. Festival days are not equally busy, so treat this as rough.",
				s.RanOutOn, onShelf, lastDays, s.LastSold.Format(cur)+u, s.LastSold.Format(cur), lastDays, onShelf, l.Base.Format(cur)+u)
		} else {
			add("info", "Ran out on the last day of the window, so last year's sale is used as it is — but it may still be less than customers wanted.")
		}
	case s.LastSold > 0:
		l.Base = s.LastSold
	case s.OwnEstimate != nil:
		l.Base, l.OwnGuess = *s.OwnEstimate, true
		add("risk", "No sale last festival: sized from your own estimate of %s, not from any history.", s.OwnEstimate.Format(cur)+u)
	default:
		l.Status = Unsized
		add("error", "It sold nothing in last year's window and has no estimate of your own, so there is nothing to size it from. Nothing is ordered. Enter your own estimate, or remove it if you are not stocking it.")
		return l
	}

	// Forecast and need.
	l.GrowthBP = p.GrowthBP
	if s.GrowthBP != nil {
		l.GrowthBP, l.GrowthOwn = *s.GrowthBP, true
		add("info", "Uses its own growth of %s instead of the plan's %s.", SignedPercent(*s.GrowthBP), SignedPercent(p.GrowthBP))
	}
	l.Forecast = Qty(mulDiv(int64(l.Base), 10000+l.GrowthBP, 10000, up))
	l.Need = clamp0(l.Forecast - s.OnHand - s.OnOrder)
	casesUp := mulDiv(int64(l.Need), 1, int64(s.CaseSize), up)
	// Extra zeros in a figure must not wrap the money round int64 or keep the
	// cash cap below buying one case at a time for minutes.
	if casesUp > maxCases || casesUp > maxMinor/int64(s.CaseCost) {
		l.Status = Unsized
		add("error", "These figures give %s cases at %s a case, more than this tool sizes for one item (%s cases, or %s). Nothing is ordered. Check the sale, the units in one case and the cost for extra zeros.",
			group(fmt.Sprint(casesUp), cur.indian()), s.CaseCost.Format(cur), group(fmt.Sprint(maxCases), cur.indian()), Minor(maxMinor).Format(cur))
		return l
	}

	// The bad season, judged on the full forecast rounded up — the most this
	// tool would ever propose.
	l.BadDemand = Qty(mulDiv(int64(l.Forecast), 10000-p.ShortfallBP, 10000, down))
	l.LimitDays = p.ClearWeeks * 7
	if s.ShelfLifeDays > 0 {
		// Stock arrives before the festival starts, so at least the festival's
		// own length is gone from its shelf life by the time leftover appears.
		if keeps := s.ShelfLifeDays - thisDays; keeps < l.LimitDays {
			l.LimitDays, l.ShelfLimited = max(keeps, 0), true
		}
	}
	full := clamp0(s.OnHand + s.OnOrder + Qty(casesUp)*s.CaseSize - l.BadDemand)
	clear := clearDays(full, s.Weekly)

	risky := l.OwnGuess
	if s.Weekly == 0 {
		risky = true
		add("risk", "It does not sell outside the festival, so any leftover waits until next year. Stocked up to the forecast (%s), a season %s under forecast leaves %s.", cases(casesUp), FormatPercent(p.ShortfallBP), full.Format(cur)+u)
	} else if full > 0 && clear > l.LimitDays {
		risky = true
		limit := fmt.Sprintf("your %d-week limit", p.ClearWeeks)
		if l.ShelfLimited {
			limit = fmt.Sprintf("the %s it still keeps after a %d-day festival (shelf life %s)", days(l.LimitDays), thisDays, days(s.ShelfLifeDays))
		}
		add("risk", "Stocked up to the forecast (%s), a season %s under forecast leaves %s, and at %s a week it takes %s to sell — longer than %s.", cases(casesUp), FormatPercent(p.ShortfallBP), full.Format(cur)+u, s.Weekly.Format(cur), days(clear), limit)
	}
	if s.OnHand+s.OnOrder > l.BadDemand && s.Weekly == 0 {
		add("risk", "The stock you already hold or have on order (%s) is more than a bad season would sell (%s).", (s.OnHand+s.OnOrder).Format(cur)+u, l.BadDemand.Format(cur)+u)
	}
	if risky {
		l.Status = Risky
		l.Proposed = mulDiv(int64(l.Need), 1, int64(s.CaseSize), down)
	} else {
		l.Status = Safe
		l.Proposed = casesUp
		if full == 0 {
			add("ok", "Sold %s last festival and sells %s a week outside it; even a season %s under forecast leaves nothing over.", s.LastSold.Format(cur)+u, s.Weekly.Format(cur), FormatPercent(p.ShortfallBP))
		} else {
			add("ok", "Sold %s last festival and sells %s a week outside it. Stocked up to the forecast (%s), a season %s under forecast leaves %s, which sells off in %s — within %s.", s.LastSold.Format(cur)+u, s.Weekly.Format(cur), cases(casesUp), FormatPercent(p.ShortfallBP), full.Format(cur)+u, days(clear), days(l.LimitDays))
		}
	}
	l.ProposedCost = Minor(l.Proposed * int64(s.CaseCost))

	// Say what whole cases did.
	got := Qty(l.Proposed) * s.CaseSize
	switch {
	case l.Need == 0:
		l.Rounding = "Stock on hand and on order already cover the forecast; nothing to order."
	case l.Proposed == 0:
		l.Rounding = fmt.Sprintf("The need of %s is less than one case of %s, and a risky item is never rounded up — so this reads nought because of rounding, not because none is needed. Decide by hand whether one case is worth it.", l.Need.Format(cur)+u, s.CaseSize.Format(cur)+u)
	case got > l.Need:
		l.Rounding = fmt.Sprintf("Rounded up to whole cases: %s more than the need of %s.", (got-l.Need).Format(cur)+u, l.Need.Format(cur)+u)
	case got < l.Need:
		l.Rounding = fmt.Sprintf("Rounded down to whole cases: %s less than the need of %s. Risky items are never rounded up.", (l.Need-got).Format(cur)+u, l.Need.Format(cur)+u)
	}
	return l
}

// clearDays is how many days the normal weekly sale takes to sell q, rounded
// up; -1 if it never sells.
func clearDays(q, weekly Qty) int {
	if q == 0 {
		return 0
	}
	if weekly == 0 {
		return -1
	}
	return int(mulDiv(int64(q), 7, int64(weekly), up))
}

// maxCases bounds one item's order. No shop's festival indent of one item
// runs to this many cases; a figure that gives more has a typing error in it.
const maxCases = 100_000

// fill spends cash on a tier one case at a time, each case going to the item
// whose proposed indent is least covered so far (ties to the earlier item),
// skipping items whose next case no longer fits. It returns the cash left.
//
// shortcut: one pass per case bought, so the work grows with cases × items;
// bounded by maxCases per item and MaxSKUs items, replace with a bulk
// proportional first pass if plans ever run to millions of cases.
func fill(tier []*Line, left int64) int64 {
	var all int64
	for _, l := range tier {
		all += l.Proposed * int64(l.CaseCost)
	}
	if all <= left {
		for _, l := range tier {
			l.Funded = l.Proposed
		}
		return left - all
	}
	for {
		best := -1
		for i, l := range tier {
			if l.Funded >= l.Proposed || int64(l.CaseCost) > left {
				continue
			}
			if best < 0 || l.Funded*tier[best].Proposed < tier[best].Funded*l.Proposed {
				best = i
			}
		}
		if best < 0 {
			return left
		}
		tier[best].Funded++
		left -= int64(tier[best].CaseCost)
	}
}

// finish fills in the figures that depend on what was actually funded.
func finish(l *Line, cur Currency) {
	if l.Status == Unsized {
		return
	}
	u := " " + l.Unit
	l.Units = Qty(l.Funded) * l.CaseSize
	l.Cost = Minor(l.Funded * int64(l.CaseCost))
	have := l.OnHand + l.OnOrder + l.Units
	l.Short = clamp0(l.Forecast - have)
	if l.Forecast > 0 {
		l.CoverPct = int(mulDiv(int64(have), 100, int64(l.Forecast), down))
	}
	l.BadLeftover = clamp0(have - l.BadDemand)
	l.BadValue = valueAt(l.BadLeftover, l)
	l.ClearDays = clearDays(l.BadLeftover, l.Weekly)
	if l.Funded < l.Proposed {
		l.Cut = fmt.Sprintf("Cash cap: %d of %d cases funded. With stock, that is %s short of the forecast of %s.", l.Funded, l.Proposed, l.Short.Format(cur)+u, l.Forecast.Format(cur)+u)
	}
}

func headline(r *Result, n int) string {
	cur := r.Currency
	if n == 0 {
		return "No items on the plan yet, so there is no indent. This is not an all-clear."
	}
	mix := plural(len(r.Safe), "repeat-seller") + ", " + plural(len(r.Risky), "risky one-off")
	if len(r.Unsized) > 0 {
		mix += fmt.Sprintf(", and %d the tool could not size — nothing is ordered for those", len(r.Unsized))
	}
	switch {
	case !r.HasCash:
		return fmt.Sprintf("Full indent %s. No cash limit has been entered, so this is not capped to anything. %s.", r.FundedCost.Format(cur), mix)
	case r.Capped:
		return fmt.Sprintf("Capped to your cash: %s of the %s full indent is funded; %s is cut. %s.", r.FundedCost.Format(cur), r.ProposedCost.Format(cur), r.CutCost.Format(cur), mix)
	default:
		return fmt.Sprintf("The full indent of %s fits the %s you have, with %s left. %s.", r.FundedCost.Format(cur), r.Budget.Format(cur), r.Left.Format(cur), mix)
	}
}

// lookAlikes names items whose names match once case, spaces and punctuation
// are removed — "Sugar 1kg" and "sugar 1 kg" — which are probably one item
// entered twice and would be ordered twice.
func lookAlikes(p *Plan) []string {
	seen := map[string][]string{}
	var keys []string
	for _, s := range p.SKUs {
		k := Key(s.Name)
		if len(seen[k]) == 0 {
			keys = append(keys, k)
		}
		seen[k] = append(seen[k], fmt.Sprintf("%q (%s)", s.Name, s.Code))
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		if len(seen[k]) > 1 {
			out = append(out, fmt.Sprintf("These look like the same item under different codes, and would be ordered twice: %v.", seen[k]))
		}
	}
	return out
}
