package indent

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// CSVHeader is the indent sheet's columns. This is the tool's own working
// layout for a purchase list, not any distributor's or authority's format.
var CSVHeader = []string{
	"class", "code", "item", "unit", "units_per_case", "cases_to_order", "units_to_order",
	"case_cost", "line_cost", "currency", "forecast", "on_hand", "on_order", "cover_pct", "cases_before_cash_cap", "note",
}

// safeCell stops a spreadsheet reading an item name such as "=SUM(...)" or
// "-5 pack" as a formula.
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// WriteCSV writes the indent, risky and unsized lines included, so the sheet
// never looks more complete than the plan is.
func WriteCSV(w io.Writer, r Result) error {
	out := csv.NewWriter(w)
	if err := out.Write(CSVHeader); err != nil {
		return err
	}
	groups := []struct {
		label string
		lines []Line
	}{{"repeat-seller", r.Safe}, {"risky one-off", r.Risky}, {"NOT SIZED", r.Unsized}}
	for _, g := range groups {
		for _, l := range g.lines {
			cover := ""
			if l.CoverPct >= 0 {
				cover = fmt.Sprint(l.CoverPct)
			}
			note := strings.TrimSpace(l.Cut + " " + l.Rounding)
			if l.Status == Unsized && len(l.Reasons) > 0 {
				note = l.Reasons[len(l.Reasons)-1].Text
			}
			row := []string{g.label, safeCell(l.Code), safeCell(l.Name), safeCell(l.Unit), l.CaseSize.Decimal(),
				fmt.Sprint(l.Funded), l.Units.Decimal(), l.CaseCost.Decimal(), l.Cost.Decimal(), string(r.Currency),
				l.Forecast.Decimal(), l.OnHand.Decimal(), l.OnOrder.Decimal(), cover, fmt.Sprint(l.Proposed), safeCell(note)}
			if err := out.Write(row); err != nil {
				return err
			}
		}
	}
	total := []string{"TOTAL", "", "", "", "", "", "", "", r.FundedCost.Decimal(), string(r.Currency), "", "", "", "", "", safeCell(r.Headline)}
	if err := out.Write(total); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}
