package indent

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

// Currency is the money a plan is priced in. A plan has exactly one; there is
// no exchange rate anywhere in this tool.
type Currency string

const (
	// INR is the Indian rupee; its minor unit is the paisa, 100 to a rupee.
	INR Currency = "INR"
	// PHP is the Philippine peso; its minor unit is the centavo, 100 to a peso.
	PHP Currency = "PHP"
)

// Valid reports whether this tool knows the currency.
func (c Currency) Valid() bool { return c == INR || c == PHP }

// Symbol is what the interface puts in front of an amount.
func (c Currency) Symbol() string {
	if c == PHP {
		return "₱"
	}
	return "₹"
}

// MinorName names a hundredth of the currency, so the unit of every stored
// figure is stated rather than assumed.
func (c Currency) MinorName() string {
	if c == PHP {
		return "centavos"
	}
	return "paise"
}

// indian reports whether figures are grouped the Indian way (1,00,000).
func (c Currency) indian() bool { return c != PHP }

// Upper bounds keep every product of two figures inside what math/big turns
// back into an int64 without loss, and refuse a typo of ten extra zeros.
const (
	maxMinor = 1_000_000_000_000_00 // one trillion rupees or pesos, in paise/centavos
	maxQty   = 1_000_000_000_000    // one billion units, in thousandths
)

// Minor is money as a whole number of paise or centavos. It is never a float.
// It travels in JSON as a decimal string ("1240.50") so the browser never
// parses it into a binary float either.
type Minor int64

// MarshalJSON writes the amount as a decimal string with two places.
func (m Minor) MarshalJSON() ([]byte, error) { return json.Marshal(m.Decimal()) }

// UnmarshalJSON reads the decimal string MarshalJSON writes.
func (m *Minor) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("an amount must be a decimal string: %w", err)
	}
	v, err := ParseMinor(s)
	if err != nil {
		return err
	}
	*m = v
	return nil
}

// Decimal is the amount with exactly two decimal places and no grouping.
func (m Minor) Decimal() string {
	v := int64(m)
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// Format is the amount as a person reads it: symbol, grouping, two places.
// Rupees group the Indian way (₹1,24,500.00), pesos the international way.
func (m Minor) Format(c Currency) string {
	v := int64(m)
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, c.Symbol(), group(fmt.Sprint(v/100), c.indian()), v%100)
}

// Qty is a quantity as a whole number of thousandths of its unit: 12.5 kg is
// 12500. Loose sugar is sold by the kilo and a sack holds 50, so quantities
// need a fraction; holding them as integers keeps 0.1 + 0.2 equal to 0.3.
// The unit itself is a separate field on the item, always.
type Qty int64

// MarshalJSON writes the quantity as a decimal string.
func (q Qty) MarshalJSON() ([]byte, error) { return json.Marshal(q.Decimal()) }

// UnmarshalJSON reads the decimal string MarshalJSON writes.
func (q *Qty) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("a quantity must be a decimal string: %w", err)
	}
	v, err := ParseQty(s)
	if err != nil {
		return err
	}
	*q = v
	return nil
}

// Decimal is the quantity without trailing zeros or grouping: 250, 12.5.
func (q Qty) Decimal() string {
	v := int64(q)
	whole, thou := v/1000, v%1000
	if thou == 0 {
		return fmt.Sprint(whole)
	}
	return strings.TrimRight(fmt.Sprintf("%d.%03d", whole, thou), "0")
}

// Format is the quantity grouped the way the plan's currency groups money.
func (q Qty) Format(c Currency) string {
	v := int64(q)
	out := group(fmt.Sprint(v/1000), c.indian())
	if thou := v % 1000; thou != 0 {
		out += strings.TrimRight(fmt.Sprintf(".%03d", thou), "0")
	}
	return out
}

// group inserts thousands separators into a string of digits.
func group(digits string, indian bool) string {
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	step := 3
	if indian {
		step = 2
	}
	var parts []string
	for len(head) > step {
		parts = append([]string{head[len(head)-step:]}, parts...)
		head = head[:len(head)-step]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(append(parts, tail), ",")
}

// ungroup removes thousands separators from the whole-number part of a typed
// figure, and only when they are well formed: Indian (1,00,000) or
// international (100,000). Anything else — a decimal comma (1,5), a short
// group (1,00,00), a stray one (80,50) — is refused, because stripping every
// comma turns 1,5 into 15 and 1,00,00 into ten thousand.
func ungroup(whole, raw string) (string, error) {
	if !strings.Contains(whole, ",") {
		return whole, nil
	}
	groups := strings.Split(whole, ",")
	last := len(groups) - 1
	intl, indian := true, true
	for i, g := range groups {
		switch {
		case i == 0:
			if len(g) < 1 || len(g) > 3 {
				intl = false
			}
			if len(g) < 1 || len(g) > 2 {
				indian = false
			}
		case i == last:
			if len(g) != 3 {
				intl, indian = false, false
			}
		default:
			if len(g) != 3 {
				intl = false
			}
			if len(g) != 2 {
				indian = false
			}
		}
	}
	if !intl && !indian {
		return "", fmt.Errorf("%q: a comma can only separate thousands, as in 1,00,000 or 100,000; for a fraction use a point, as in 1.5", raw)
	}
	return strings.Join(groups, ""), nil
}

// parseUnsigned reads a non-negative decimal with at most `places` decimal
// places and returns it scaled by 10^places.
func parseUnsigned(raw string, places int, limit int64, what string) (int64, error) {
	text := strings.TrimSpace(raw)
	for _, prefix := range []string{"₹", "₱", "Rs.", "Rs", "PHP", "INR", "P"} {
		if strings.HasPrefix(text, prefix) {
			text = strings.TrimSpace(strings.TrimPrefix(text, prefix))
			break
		}
	}
	if text == "" {
		return 0, fmt.Errorf("no %s given", what)
	}
	if text[0] == '-' {
		return 0, fmt.Errorf("%q: %s cannot be negative", raw, what)
	}
	text = strings.TrimPrefix(text, "+")
	whole, frac, hasFrac := strings.Cut(text, ".")
	whole, err := ungroup(whole, raw)
	if err != nil {
		return 0, err
	}
	if whole == "" {
		whole = "0"
	}
	if hasFrac && frac == "" {
		return 0, fmt.Errorf("%q is not a %s", raw, what)
	}
	if len(frac) > places {
		return 0, fmt.Errorf("%q has more than %d decimal places for a %s", raw, places, what)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%q is not a %s", raw, what)
			}
		}
	}
	for len(frac) < places {
		frac += "0"
	}
	var v int64
	for _, r := range whole + frac {
		v = v*10 + int64(r-'0')
		if v > limit {
			return 0, fmt.Errorf("%q is larger than this tool will hold", raw)
		}
	}
	return v, nil
}

// ParseMinor reads money as typed: "1240", "1,240.5", "₹1,24,500.00".
// A third decimal place is refused rather than rounded.
func ParseMinor(raw string) (Minor, error) {
	v, err := parseUnsigned(raw, 2, maxMinor, "amount")
	return Minor(v), err
}

// ParseQty reads a quantity with up to three decimal places.
func ParseQty(raw string) (Qty, error) {
	v, err := parseUnsigned(raw, 3, maxQty, "quantity")
	return Qty(v), err
}

// ParsePercent reads a percentage with up to two decimal places — "10",
// "12.5%", "-5" — and returns basis points (hundredths of a per cent).
func ParsePercent(raw string) (int64, error) {
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	negative := strings.HasPrefix(text, "-")
	v, err := parseUnsigned(strings.TrimPrefix(text, "-"), 2, 100_000_00, "percentage")
	if err != nil {
		return 0, err
	}
	if negative {
		v = -v
	}
	return v, nil
}

// FormatPercent writes basis points as a percentage: 1250 is "12.5%".
func FormatPercent(bp int64) string {
	sign := ""
	if bp < 0 {
		sign, bp = "-", -bp
	}
	out := fmt.Sprintf("%d.%02d", bp/100, bp%100)
	out = strings.TrimSuffix(strings.TrimRight(out, "0"), ".")
	return sign + out + "%"
}

// SignedPercent is FormatPercent with an explicit plus for growth figures.
func SignedPercent(bp int64) string {
	if bp > 0 {
		return "+" + FormatPercent(bp)
	}
	return FormatPercent(bp)
}

// Rounding modes for mulDiv.
type rounding int

const (
	down   rounding = iota // toward zero; every input here is non-negative
	up                     // away from zero
	halfUp                 // nearest, a half going up
)

// mulDiv is a*b/c in exact arithmetic, rounded as asked. Every rounding in
// the tool goes through here, so each one is named where it happens.
func mulDiv(a, b, c int64, mode rounding) int64 {
	if c == 0 {
		panic("indent: division by zero")
	}
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(c)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	if r.Sign() != 0 {
		switch mode {
		case up:
			q.Add(q, big.NewInt(1))
		case halfUp:
			if new(big.Int).Mul(r, big.NewInt(2)).Cmp(d) >= 0 {
				q.Add(q, big.NewInt(1))
			}
		}
	}
	return q.Int64()
}
