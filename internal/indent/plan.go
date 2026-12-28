package indent

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Date is a calendar day written YYYY-MM-DD. The empty string is "not given".
type Date string

const dateLayout = "2006-01-02"

// ParseDate reads a YYYY-MM-DD date; an empty string is no date.
func ParseDate(raw string) (Date, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", nil
	}
	t, err := time.Parse(dateLayout, text)
	if err != nil {
		return "", fmt.Errorf("%q is not a date written YYYY-MM-DD", raw)
	}
	return Date(t.Format(dateLayout)), nil
}

func (d Date) time() time.Time { t, _ := time.Parse(dateLayout, string(d)); return t }

// daysInclusive counts the days from a to b, both included.
func daysInclusive(a, b Date) int { return int(b.time().Sub(a.time()).Hours()/24) + 1 }

// maxWindowDays bounds a festival window: a season longer than this is not a
// festival, and the arithmetic below assumes a short one.
const maxWindowDays = 120

// MaxSKUs bounds one plan. A provision store's festival list is dozens of
// lines, not thousands.
const MaxSKUs = 500

// Plan is one festival's indent: the festival, the two windows compared, the
// growth and cash inputs, and the items. One plan lives in one data file.
type Plan struct {
	Name     string   `json:"name"`
	Market   string   `json:"market"` // "IN" or "PH": a label only
	Currency Currency `json:"currency"`
	// LastFrom..LastTo is the stretch of last year's sales being compared;
	// ThisFrom..ThisTo is this year's festival. Both are typed by the owner:
	// Diwali, Onam, Ramadan and Undas do not fall on the same dates each year,
	// and this tool carries no festival calendar.
	LastFrom Date `json:"lastFrom"`
	LastTo   Date `json:"lastTo"`
	ThisFrom Date `json:"thisFrom"`
	ThisTo   Date `json:"thisTo"`
	// GrowthBP is the expected change on last year, in basis points.
	GrowthBP int64 `json:"growthBP"`
	// Budget is the cash available for the indent; nil means none was entered,
	// which is not the same as zero.
	Budget *Minor `json:"budget"`
	// ShortfallBP is how far below forecast a bad season is assumed to land,
	// used only to test whether an item's leftover would clear.
	ShortfallBP int64 `json:"shortfallBP"`
	// ClearWeeks is how long the owner will tolerate leftover stock sitting.
	ClearWeeks int   `json:"clearWeeks"`
	SKUs       []SKU `json:"skus"`
}

// Defaults for the two risk settings. They are this tool's own starting
// figures, not anybody's rule, and the interface says so.
const (
	DefaultShortfallBP = 3000 // a bad season sells 30% under forecast
	DefaultClearWeeks  = 8
)

// NewPlan is an empty plan with the tool's starting risk settings.
func NewPlan() *Plan {
	return &Plan{Market: "IN", Currency: INR, ShortfallBP: DefaultShortfallBP, ClearWeeks: DefaultClearWeeks, SKUs: []SKU{}}
}

// Normalise repairs what a hand-edited or older file may leave out.
func (p *Plan) Normalise() {
	if p.SKUs == nil {
		p.SKUs = []SKU{}
	}
	if p.Currency == "" {
		p.Currency = INR
	}
	if p.Market != "PH" {
		p.Market = "IN"
	}
	if p.ClearWeeks <= 0 {
		p.ClearWeeks = DefaultClearWeeks
	}
}

// Check re-reads a loaded plan through the same rules the forms apply, so a
// hand-edited or damaged file (a case of 0 units, a date that is not a date,
// an unknown currency, one code twice) is refused instead of being sized.
func (p *Plan) Check() error {
	if !p.Currency.Valid() {
		return fmt.Errorf("currency %q is not INR or PHP", p.Currency)
	}
	q := NewPlan()
	q.Currency = p.Currency
	if p.Name != "" || p.LastFrom != "" || p.LastTo != "" || p.ThisFrom != "" || p.ThisTo != "" {
		if _, err := q.ApplyPlanInput(p.Input()); err != nil {
			return err
		}
	}
	for _, s := range p.SKUs {
		in := s.Input()
		in.Was = ""
		if _, err := ParseDate(in.RanOutOn); err != nil {
			return fmt.Errorf("item %q: %w", s.Code, err)
		}
		// A ran-out date left outside a since-changed window is shown as not
		// sized when the plan is worked out; it is not a damaged file.
		in.RanOut, in.RanOutOn = false, ""
		if _, err := q.PutSKU(in); err != nil {
			return fmt.Errorf("item %q: %w", s.Code, err)
		}
	}
	return nil
}

// Ready lists what the plan still needs before an indent can be sized.
func (p *Plan) Missing() []string {
	var out []string
	if strings.TrimSpace(p.Name) == "" {
		out = append(out, "a name for the festival plan")
	}
	if p.LastFrom == "" || p.LastTo == "" {
		out = append(out, "the dates of last year's festival window")
	}
	if p.ThisFrom == "" || p.ThisTo == "" {
		out = append(out, "the dates of this year's festival window")
	}
	return out
}

// SKU is one item on the festival list, as the owner entered it.
type SKU struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Unit string `json:"unit"` // what one unit is: pcs, kg, packet, litre
	// CaseSize is how many units one case (the distributor's order step) holds.
	CaseSize Qty `json:"caseSize"`
	// CaseCost is what one case costs, in paise or centavos.
	CaseCost Minor `json:"caseCost"`
	// LastSold is what sold in last year's window. Zero means a new item.
	LastSold Qty `json:"lastSold"`
	// RanOutOn is the day last year's stock ran out inside the window, if it did.
	RanOutOn Date `json:"ranOutOn"`
	// OwnEstimate is the owner's own guess, only for an item with no sales last year.
	OwnEstimate *Qty `json:"ownEstimate"`
	// Weekly is the normal weekly sale outside the festival. Zero means a
	// festival-only item.
	Weekly  Qty `json:"weekly"`
	OnHand  Qty `json:"onHand"`
	OnOrder Qty `json:"onOrder"`
	// GrowthBP overrides the plan's growth for this item; nil uses the plan's.
	GrowthBP *int64 `json:"growthBP"`
	// ShelfLifeDays is how long the item keeps from receipt; 0 means it keeps
	// for months and does not limit clearing.
	ShelfLifeDays int `json:"shelfLifeDays"`
}

// Key is the form two codes are compared in: lower case, letters and digits
// only. "ATTA-5", "atta 5" and "Atta5" are one item, not three.
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// PlanInput is the plan settings form, every figure as typed.
type PlanInput struct {
	Name       string `json:"name"`
	Market     string `json:"market"`
	Currency   string `json:"currency"`
	LastFrom   string `json:"lastFrom"`
	LastTo     string `json:"lastTo"`
	ThisFrom   string `json:"thisFrom"`
	ThisTo     string `json:"thisTo"`
	Growth     string `json:"growth"`
	Budget     string `json:"budget"`
	Shortfall  string `json:"shortfall"`
	ClearWeeks string `json:"clearWeeks"`
}

func field(name string, err error) error { return fmt.Errorf("%s: %w", name, err) }

func window(fromRaw, toRaw, which string) (Date, Date, error) {
	from, err := ParseDate(fromRaw)
	if err != nil {
		return "", "", field(which+" starts", err)
	}
	to, err := ParseDate(toRaw)
	if err != nil {
		return "", "", field(which+" ends", err)
	}
	if from == "" || to == "" {
		return "", "", fmt.Errorf("%s needs both a first and a last day", which)
	}
	if to < from {
		return "", "", fmt.Errorf("%s ends on %s, before it starts on %s", which, to, from)
	}
	if n := daysInclusive(from, to); n > maxWindowDays {
		return "", "", fmt.Errorf("%s is %d days long; a festival window here is at most %d", which, n, maxWindowDays)
	}
	return from, to, nil
}

// ApplyPlanInput validates the settings form and writes it into the plan.
// It returns the codes of items that keep their own growth figure, so the
// caller can say which items a change of plan growth did not reach.
func (p *Plan) ApplyPlanInput(in PlanInput) ([]string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("give the plan a name, such as the festival and year")
	}
	if len(name) > 120 {
		return nil, fmt.Errorf("the plan name is longer than 120 characters")
	}
	market := strings.ToUpper(strings.TrimSpace(in.Market))
	if market != "IN" && market != "PH" {
		return nil, fmt.Errorf("market %q is not IN or PH", in.Market)
	}
	cur := Currency(strings.ToUpper(strings.TrimSpace(in.Currency)))
	if !cur.Valid() {
		return nil, fmt.Errorf("currency %q is not INR or PHP", in.Currency)
	}
	// Changing the currency would relabel every case cost already typed.
	if cur != p.Currency && len(p.SKUs) > 0 {
		return nil, fmt.Errorf("%d items already carry costs in %s; changing the currency would relabel them without converting anything. Remove the items first, or start a new data file for a plan in %s", len(p.SKUs), p.Currency, cur)
	}
	lastFrom, lastTo, err := window(in.LastFrom, in.LastTo, "last year's window")
	if err != nil {
		return nil, err
	}
	thisFrom, thisTo, err := window(in.ThisFrom, in.ThisTo, "this year's window")
	if err != nil {
		return nil, err
	}
	if thisFrom <= lastTo {
		return nil, fmt.Errorf("this year's window starts on %s, not after last year's ends on %s", thisFrom, lastTo)
	}
	growth, err := ParsePercent(in.Growth)
	if err != nil {
		return nil, field("growth on last year", err)
	}
	if growth <= -10000 || growth > 50000 {
		return nil, fmt.Errorf("growth of %s is outside what this tool plans for (above -100%%, at most +500%%)", FormatPercent(growth))
	}
	var budget *Minor
	if strings.TrimSpace(in.Budget) != "" {
		b, err := ParseMinor(in.Budget)
		if err != nil {
			return nil, field("cash available", err)
		}
		budget = &b
	}
	shortfall, err := ParsePercent(in.Shortfall)
	if err != nil {
		return nil, field("bad-season shortfall", err)
	}
	if shortfall < 0 || shortfall >= 10000 {
		return nil, fmt.Errorf("a bad-season shortfall of %s is not between 0%% and 99.99%%", FormatPercent(shortfall))
	}
	weeks, err := strconv.Atoi(strings.TrimSpace(in.ClearWeeks))
	if err != nil || weeks < 1 || weeks > 104 {
		return nil, fmt.Errorf("weeks to clear leftover stock: %q is not a whole number from 1 to 104", in.ClearWeeks)
	}

	p.Name, p.Market, p.Currency = name, market, cur
	p.LastFrom, p.LastTo, p.ThisFrom, p.ThisTo = lastFrom, lastTo, thisFrom, thisTo
	p.GrowthBP, p.Budget, p.ShortfallBP, p.ClearWeeks = growth, budget, shortfall, weeks
	var own []string
	for _, s := range p.SKUs {
		if s.GrowthBP != nil {
			own = append(own, s.Code)
		}
	}
	return own, nil
}

// SKUInput is the item form, every figure as typed. Was is the code of the
// item being edited, empty for a new one.
type SKUInput struct {
	Was         string `json:"was"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	CaseSize    string `json:"caseSize"`
	CaseCost    string `json:"caseCost"`
	LastSold    string `json:"lastSold"`
	RanOut      bool   `json:"ranOut"`
	RanOutOn    string `json:"ranOutOn"`
	OwnEstimate string `json:"ownEstimate"`
	Weekly      string `json:"weekly"`
	OnHand      string `json:"onHand"`
	OnOrder     string `json:"onOrder"`
	Growth      string `json:"growth"`
	Perishable  string `json:"perishable"` // "yes" or "no": no default, it must be chosen
	ShelfLife   string `json:"shelfLife"`
}

func text(raw, what string, limit int, required bool) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" && required {
		return "", fmt.Errorf("%s is required", what)
	}
	if len(v) > limit {
		return "", fmt.Errorf("%s is longer than %d characters", what, limit)
	}
	return v, nil
}

func qty(raw, what string) (Qty, error) {
	q, err := ParseQty(raw)
	if err != nil {
		return 0, field(what, err)
	}
	return q, nil
}

// parseSKU validates one item form against the plan it goes into.
func (p *Plan) parseSKU(in SKUInput) (SKU, error) {
	var s SKU
	var err error
	if s.Code, err = text(in.Code, "the item code", 40, true); err != nil {
		return s, err
	}
	if Key(s.Code) == "" {
		return s, fmt.Errorf("the item code %q has no letters or digits in it", s.Code)
	}
	if s.Name, err = text(in.Name, "the item name", 120, true); err != nil {
		return s, err
	}
	if s.Unit, err = text(in.Unit, "the unit (pcs, kg, packet…)", 20, true); err != nil {
		return s, err
	}
	if s.CaseSize, err = qty(in.CaseSize, "units in one case"); err != nil {
		return s, err
	}
	if s.CaseSize <= 0 {
		return s, fmt.Errorf("units in one case must be more than nought; for loose stock bought by the unit, enter 1")
	}
	if s.CaseCost, err = ParseMinor(in.CaseCost); err != nil {
		return s, field("cost of one case", err)
	}
	if s.CaseCost <= 0 {
		return s, fmt.Errorf("the cost of one case must be more than nought")
	}
	if s.LastSold, err = qty(in.LastSold, "sold in last year's window"); err != nil {
		return s, err
	}
	if in.RanOut {
		if s.LastSold == 0 {
			return s, fmt.Errorf("an item that sold nothing last year cannot have run out")
		}
		if p.LastFrom == "" || p.LastTo == "" {
			return s, fmt.Errorf("set last year's festival window in the plan before recording a ran-out date")
		}
		if s.RanOutOn, err = ParseDate(in.RanOutOn); err != nil {
			return s, field("ran out on", err)
		}
		if s.RanOutOn == "" {
			return s, fmt.Errorf("give the day it ran out, or untick 'ran out'")
		}
		if s.RanOutOn < p.LastFrom || s.RanOutOn > p.LastTo {
			return s, fmt.Errorf("it ran out on %s, outside last year's window %s to %s", s.RanOutOn, p.LastFrom, p.LastTo)
		}
	}
	if strings.TrimSpace(in.OwnEstimate) != "" {
		if s.LastSold > 0 {
			return s, fmt.Errorf("your own estimate is only for an item that sold nothing last year; this one sold %s, which is what the plan uses", s.LastSold.Decimal())
		}
		e, err := qty(in.OwnEstimate, "your own estimate")
		if err != nil {
			return s, err
		}
		s.OwnEstimate = &e
	}
	if s.Weekly, err = qty(in.Weekly, "normal weekly sale outside the festival"); err != nil {
		return s, err
	}
	if s.OnHand, err = qty(in.OnHand, "stock on hand"); err != nil {
		return s, err
	}
	if s.OnOrder, err = qty(in.OnOrder, "already on order"); err != nil {
		return s, err
	}
	if strings.TrimSpace(in.Growth) != "" {
		g, err := ParsePercent(in.Growth)
		if err != nil {
			return s, field("this item's own growth", err)
		}
		if g <= -10000 || g > 50000 {
			return s, fmt.Errorf("growth of %s is outside what this tool plans for (above -100%%, at most +500%%)", FormatPercent(g))
		}
		s.GrowthBP = &g
	}
	switch strings.TrimSpace(in.Perishable) {
	case "no":
	case "yes":
		days, err := strconv.Atoi(strings.TrimSpace(in.ShelfLife))
		if err != nil || days < 1 || days > 3650 {
			return s, fmt.Errorf("shelf life: %q is not a whole number of days from 1 to 3650", in.ShelfLife)
		}
		s.ShelfLifeDays = days
	default:
		return s, fmt.Errorf("say whether the item spoils within weeks (perishable) or keeps for months")
	}
	return s, nil
}

// PutSKU adds an item, or replaces the one whose code is in.Was.
func (p *Plan) PutSKU(in SKUInput) (SKU, error) {
	s, err := p.parseSKU(in)
	if err != nil {
		return s, err
	}
	at := -1
	if strings.TrimSpace(in.Was) != "" {
		for i := range p.SKUs {
			if Key(p.SKUs[i].Code) == Key(in.Was) {
				at = i
			}
		}
		if at < 0 {
			return s, fmt.Errorf("no item %q is on the plan to edit", in.Was)
		}
	}
	for i, other := range p.SKUs {
		if i != at && Key(other.Code) == Key(s.Code) {
			return s, fmt.Errorf("item code %q is already on the plan as %q (%s); codes are matched ignoring case, spaces and punctuation", s.Code, other.Code, other.Name)
		}
	}
	if at < 0 {
		if len(p.SKUs) >= MaxSKUs {
			return s, fmt.Errorf("a plan holds at most %d items", MaxSKUs)
		}
		p.SKUs = append(p.SKUs, s)
	} else {
		p.SKUs[at] = s
	}
	return s, nil
}

// RemoveSKU deletes an item by code. It reports whether there was one.
func (p *Plan) RemoveSKU(code string) bool {
	for i := range p.SKUs {
		if Key(p.SKUs[i].Code) == Key(code) {
			p.SKUs = append(p.SKUs[:i], p.SKUs[i+1:]...)
			return true
		}
	}
	return false
}

func percentText(bp int64) string { return strings.TrimSuffix(FormatPercent(bp), "%") }

// Input is the plan written back into its form, so the interface can show
// what is saved in the same shape it is typed.
func (p *Plan) Input() PlanInput {
	in := PlanInput{Name: p.Name, Market: p.Market, Currency: string(p.Currency),
		LastFrom: string(p.LastFrom), LastTo: string(p.LastTo), ThisFrom: string(p.ThisFrom), ThisTo: string(p.ThisTo),
		Growth: percentText(p.GrowthBP), Shortfall: percentText(p.ShortfallBP), ClearWeeks: strconv.Itoa(p.ClearWeeks)}
	if p.Budget != nil {
		in.Budget = p.Budget.Decimal()
	}
	return in
}

// Input is the item written back into its form.
func (s SKU) Input() SKUInput {
	in := SKUInput{Was: s.Code, Code: s.Code, Name: s.Name, Unit: s.Unit, CaseSize: s.CaseSize.Decimal(), CaseCost: s.CaseCost.Decimal(),
		LastSold: s.LastSold.Decimal(), RanOut: s.RanOutOn != "", RanOutOn: string(s.RanOutOn), Weekly: s.Weekly.Decimal(),
		OnHand: s.OnHand.Decimal(), OnOrder: s.OnOrder.Decimal(), Perishable: "no"}
	if s.OwnEstimate != nil {
		in.OwnEstimate = s.OwnEstimate.Decimal()
	}
	if s.GrowthBP != nil {
		in.Growth = percentText(*s.GrowthBP)
	}
	if s.ShelfLifeDays > 0 {
		in.Perishable, in.ShelfLife = "yes", strconv.Itoa(s.ShelfLifeDays)
	}
	return in
}
