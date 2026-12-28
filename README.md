# Festival & Season Indent Planner

Part of **Open MSME**, a set of free, open-source tools for micro and small businesses in India and the Philippines: <https://sreenivas-sadhu-prabhakara.github.io/openmsme/>

Festival buying is usually done from memory and from distributor pressure. The result is that a shop runs out of its hero items halfway through the festival, or sits on dead stock for months afterwards. This tool works out the festival indent **item by item** from last year's sales around the same festival, a growth figure and the stock already held. It **caps the indent to the cash available** and **separates safe repeat-sellers from risky one-offs**.

It is a single Go binary using only the standard library. It serves a small web interface on `127.0.0.1` and keeps the plan in one local JSON file. **It makes no network request of any kind.**

## What it does

- **Sizes each item.** Forecast = last year's sale in the window × (1 + growth). Need = forecast − the stock still on hand when the festival starts (today's count less what normal trade sells before then) − stock already on order, never below nought. An item can carry its own growth figure instead of the plan's.
- **Treats a stock-out as a floor.** If an item ran out on day *k* of an *n*-day window last year, its sale is stretched at the same daily pace to the whole window (sold × n ÷ k). The tool shows the sum and flags the estimate as rough.
- **Classifies each item, and shows the rule it used.** An item is a **repeat-seller** only if it sold last festival, sells in an ordinary week, and, stocked up to the forecast, the leftover from a bad season (forecast less the shortfall %, 30% to start with) sells at its ordinary weekly rate within the clearing limit (8 weeks to start with). For a perishable item the limit is also capped at the shelf life left after the festival. Anything else is a **risky one-off**: festival-only items, slow sellers, and new items sized from the owner's own estimate.
- **Rounds to whole cases in the safe direction.** Repeat-sellers are rounded up and one-offs rounded down. A one-off whose need is less than one case shows *nought because of rounding*, never "none needed".
- **Caps the indent to cash.** Repeat-sellers are funded first, one case at a time to the least-covered item (ties go to the earlier item), skipping any item whose next case no longer fits. One-offs are funded the same way from what is left. Every cut item shows its funded and proposed cases and how far short of forecast it ends up. With no cash figure, the indent says it is **not capped**.
- **Shows the dead-stock risk.** For each item it shows what a bad season leaves, its value at cost and the days it takes to sell. It totals the dead stock tied up in risky one-offs.
- **Exports the indent** as CSV (unsized items included and marked `NOT SIZED`) and prints it.

## Who it's for

Grocers, kirana and provision stores, and sari-sari stores that stock up for demand spikes: Diwali, Onam, Raksha Bandhan and Ramadan in India; Christmas, the town fiesta and Undas in the Philippines.

## How it could mislead you, and what it does about each

| Risk | What the tool does | Test |
|---|---|---|
| Last year's sales were cut short by a stock-out, so the plan repeats the stock-out | A ran-out date gives a stretched estimate with its sum shown and marked rough; a date outside the window as it now stands makes the item **not sized** | `TestWorkedExampleUncapped`, `TestRanOutDateOutsideAChangedWindowIsLoud` |
| The festival moved (lunar calendar), so the wrong weeks get compared | No built-in calendar: both windows are typed. A difference in window length is warned and never silently scaled | `TestRanOutDateOutsideAChangedWindowIsLoud` |
| Stock on hand is forgotten, so the shop double-buys | Stock on hand is required (empty is not nought); stock on order is netted too | `TestStockOnHandAndOnOrderAreNetted` |
| The cash cap cuts hero items, or rounding hides a cut | Repeat-sellers are funded first at equal coverage, every cut is named, spend never exceeds cash, rounding to nought is called out, and "no cash entered" never reads as capped | `TestCashCapFundsRepeatSellersFirst`, `TestCashCapNeverOverspends`, `TestRiskyRoundedToNothingSaysSo` |
| A one-off is called safe | The safe rule needs history, an ordinary weekly sale, and clearing within the limit and the shelf life. Every verdict lists its reasons, and an own-estimate item is always risky | `TestShelfLifeMakesARepeatSellerRisky`, `TestSlowLeftoverIsRisky`, `TestEveryVerdictHasReasons` |
| A figure is typed wrong, or one item is entered twice | Strict comma grouping (`1,5`, `1,00,00` and `80,50` are refused), integer paise or centavos, codes matched ignoring case, spaces and punctuation, look-alike names warned, an item with no history marked **not sized** instead of nought | `num_test.go`, `TestCodesMatchIgnoringCaseAndPunctuation`, `TestNoHistoryIsUnsizedNotZero` |

## The rules it implements

No statute, notification or regulator governs how a shop sizes a festival indent, and this tool cites none. Every rule it applies is its own convention, can be changed where marked, and is shown in the interface next to the result it produced.

| Rule | Value | Source |
|---|---|---|
| Bad-season shortfall used to test leftover | 30% under forecast, editable | This tool's own starting figure |
| Leftover must sell within | 8 weeks, editable | This tool's own starting figure |
| Shelf life left after the festival | shelf life − this year's window length | This tool's convention (stock arrives before the festival starts) |
| Stock-out estimate | sold × window days ÷ days on shelf, rounded up | This tool's convention (straight line, flagged rough) |
| Forecast rounding | up, to the next thousandth of a unit | This tool's convention |
| Bad-season demand rounding | down, to a thousandth | This tool's convention (errs towards calling leftover larger) |
| Cover % | rounded down | So a shortfall never reads as 100% |
| Money | integers in paise or centavos; line cost = cases × case cost (no rounding); leftover value at cost rounded to the nearest paisa or centavo, half up | This tool's convention |

## Install and run

```sh
go build
./festival-season-indent-planner -addr 127.0.0.1:8080 -data ./diwali-2026-data.json
# open http://127.0.0.1:8080
go test ./...
```

Use a separate data file for each festival plan. The data file is written atomically with mode `0600`, so only your own user account on the machine (and an administrator) can read it. A damaged, empty or cut-off data file, or one holding a figure the forms would refuse, is refused at startup with a message, rather than opened as an empty plan or sized.

## Scope and accuracy: what it does NOT do

- It does **not** forecast from anything except the figures you type: no weather, competition, distributor schemes, prices or trends. Growth is your own judgement.
- It carries **no festival calendar**. You enter last year's and this year's windows yourself.
- The stock-out estimate is a straight line, while festival days are not equally busy. Treat it as rough.
- It plans **one festival per data file**. It does not import an item list from a spreadsheet; items are typed one at a time.
- The CSV is **this tool's own working layout** for a purchase list. It is not a distributor's, a GST or a BIR format.
- It does not place orders, contact distributors, or sync between devices.
- No currency conversion: a plan is in INR or PHP, and the currency is locked once items carry costs.

MIT licensed. See `LICENSE`.
