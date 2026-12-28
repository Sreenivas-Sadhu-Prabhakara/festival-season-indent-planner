package indent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseMinorAcceptsWellFormedGrouping(t *testing.T) {
	cases := map[string]Minor{
		"1240":          124000,
		"1240.5":        124050,
		"₹1,24,500.00":  12450000, // Indian grouping
		"124,500.00":    12450000, // international grouping
		"1,000":         100000,
		"10,00,000":     100000000,
		"1,000,000":     100000000,
		"P8,050":        805000,
		"PHP 12,345.67": 1234567,
		".5":            50,
		"0":             0,
	}
	for raw, want := range cases {
		got, err := ParseMinor(raw)
		if err != nil || got != want {
			t.Errorf("ParseMinor(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
}

// Trap 25: stripping every comma turned 1,5 into 15 and 1,00,00 into 10,000.
func TestParseMinorRefusesMalformedCommas(t *testing.T) {
	for _, raw := range []string{"1,5", "1,00,00", "80,50", "1,000,00", ",100", "1,,000", "12,34", "1234,567", "1,0000"} {
		got, err := ParseMinor(raw)
		if err == nil {
			t.Errorf("ParseMinor(%q) = %d, want a refusal", raw, got)
			continue
		}
		if !strings.Contains(err.Error(), raw) {
			t.Errorf("ParseMinor(%q): the message %q does not say what was typed", raw, err)
		}
	}
	if _, err := ParseQty("1,5"); err == nil {
		t.Error("ParseQty(1,5) accepted a decimal comma")
	}
}

func TestParseMinorRefusesOtherNonsense(t *testing.T) {
	for _, raw := range []string{"", "  ", "-5", "12.345", "1.", "abc", "1 000", "12e3"} {
		if got, err := ParseMinor(raw); err == nil {
			t.Errorf("ParseMinor(%q) = %d, want a refusal", raw, got)
		}
	}
	if _, err := ParseMinor("99999999999999999999"); err == nil {
		t.Error("an absurd amount was accepted")
	}
}

func TestParseQty(t *testing.T) {
	cases := map[string]Qty{"12.5": 12500, "0.125": 125, "1,00,000": 100000000, "50": 50000}
	for raw, want := range cases {
		if got, err := ParseQty(raw); err != nil || got != want {
			t.Errorf("ParseQty(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
	if _, err := ParseQty("1.2345"); err == nil {
		t.Error("a fourth decimal place was accepted")
	}
}

func TestParsePercent(t *testing.T) {
	cases := map[string]int64{"10": 1000, "12.5%": 1250, "-5": -500, " 0 ": 0, "0.25": 25}
	for raw, want := range cases {
		if got, err := ParsePercent(raw); err != nil || got != want {
			t.Errorf("ParsePercent(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "1,5", "10.125", "ten"} {
		if _, err := ParsePercent(raw); err == nil {
			t.Errorf("ParsePercent(%q) accepted", raw)
		}
	}
	if FormatPercent(1250) != "12.5%" || SignedPercent(1000) != "+10%" || SignedPercent(-550) != "-5.5%" || FormatPercent(0) != "0%" {
		t.Error("percent formatting is wrong")
	}
}

func TestFormatGroupsByCurrency(t *testing.T) {
	if got := Minor(12450000).Format(INR); got != "₹1,24,500.00" {
		t.Errorf("INR format = %q", got)
	}
	if got := Minor(12450000).Format(PHP); got != "₱124,500.00" {
		t.Errorf("PHP format = %q", got)
	}
	if got := Minor(5).Format(INR); got != "₹0.05" {
		t.Errorf("small amount = %q", got)
	}
	if got := Qty(1234567500).Format(INR); got != "12,34,567.5" {
		t.Errorf("qty format = %q", got)
	}
}

func TestMoneyTravelsAsString(t *testing.T) {
	raw, _ := json.Marshal(struct {
		M Minor `json:"m"`
		Q Qty   `json:"q"`
	}{124050, 12500})
	if string(raw) != `{"m":"1240.50","q":"12.5"}` {
		t.Errorf("JSON = %s", raw)
	}
	var back Minor
	if err := json.Unmarshal([]byte(`"1240.50"`), &back); err != nil || back != 124050 {
		t.Errorf("round trip = %d, %v", back, err)
	}
	if err := json.Unmarshal([]byte(`1240.5`), &back); err == nil {
		t.Error("a bare JSON float was accepted as money")
	}
}

func TestMulDivRounding(t *testing.T) {
	if mulDiv(7, 1, 2, down) != 3 || mulDiv(7, 1, 2, up) != 4 || mulDiv(7, 1, 2, halfUp) != 4 || mulDiv(5, 1, 4, halfUp) != 1 || mulDiv(8, 1, 2, up) != 4 {
		t.Error("mulDiv rounding is wrong")
	}
}
