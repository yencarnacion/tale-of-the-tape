# Tale of the Tape

A private, local Go/SQLite day-trading review journal for U.S. equities. It
imports Yamir Trading Tools (YTT) journal ZIPs and Thinkorswim statements, reconstructs canonical
flat-to-flat trades, and serves an embedded browser UI on loopback only.

## Start

```bash
cp .env.example .env          # Massive is optional
./go.sh                       # http://127.0.0.1:3000
./go.sh import -file import/example-statements.zip
./go.sh enrich -date 2026-01-02
./go.sh enrich -start 2026-01-01 -end 2026-01-31
./go.sh daily-loss-report -max-daily-loss 3000
./go.sh daily-loss-report -start 2026-07-01 -min-loss 2000 -max-loss 3000 -loss-step 100
./go.sh backup
./go.sh verify
```

Use Thinkorswim's Account Statement export. The importer finds the cash
transaction section headed `DATE,TIME,TYPE,...` and accepts `TRD` stock/ETF
descriptions such as `BOT +500 IBIT @50.10` and `SOLD -500 IBIT @50.40`.
Options and non-trade rows are retained as rejected/skipped import diagnostics;
they are never interpreted as equities. ZIP archives of many statements are
accepted and deduplicated by file SHA-256 and stable execution fingerprints.

## YTT journals and tag performance

Start Tale with `./go.sh`. In the YTT journal select a New York session,
choose **+ Tags** for each trade and use **Export day to Tale**. With both
apps open, **Refresh Tale tags** in YTT pulls active tag suggestions from
this Mac. Statements and market-data subscriptions are optional for tagging.

1. In **Import**, select the private journal ZIP, then **Preview**. Check
   closed and open trades, gross P&L, reviews and matched executions.
2. **Commit import** adds missing fills and attaches reviews. The same
   ZIP is safe to import again. A later full-day export can extend an
   earlier one after a position closes. Original Tale notes and assignments
   stay intact. Journal trade and day notes have a separate revision history.
   Names are matched ignoring case and extra spaces. Existing Tale colors
   are preserved. Re-import is additive. Remove an unwanted tag in Tale too.
3. In [Tag stats](http://127.0.0.1:3000/#tags) choose dates and **Apply**.
   Search narrows the list of tags. **Focus** selects a setup for the whole
   page. Use **And** for a second tag. Expand **Monthly results** to compare
   periods. Click a tag to inspect its trades. Clear the cohort to start over.

Each flat-to-flat intraday position counts once in the total and once per
assigned tag. Open positions are excluded. Tag rows can overlap and should
not be summed. Win rate divides wins by all closed trades, including
scratches (default ±$0.01). EV per trade is the historical mean after
recorded costs. Decisive EV and profit factor exclude scratches. Profit
factor is winning dollars divided by absolute losing dollars. No losses
leaves that ratio undefined. **EV without** uses the rest of the selection.
The 95% Wilson range describes sampling uncertainty under independence.
Trades from a single session may be related. Check trade and day counts
before drawing conclusions. Avoid outcome filters when estimating a setup.

YTT results are provisional until matched to a statement. Use **Exclude
unreconciled YTT trades** for statement-only analysis. To reconcile, import
the matching Thinkorswim statement in either order. Confirm account ownership
in the preview. Each overlapping symbol and New York date must have matching
ordered fills, including side, quantity, price and time to the second.
Disagreements stop the import. Correct the source before trying again.
Statement costs take precedence. Recalculate MFE/MAE when changed costs
invalidate a cached excursion. Plans appear separately from initial risk.
Average R uses only trades with qualifying stop evidence. Only a recorded
original working stop can supply YTT risk when statement evidence is missing.

The CLI also accepts `./go.sh import -file path/to/ytt-journal-YYYY-MM-DD.zip`
for imports without new cross-source matches. Use the local preview for
matches requiring confirmation. Treat archives as private. Keep the shared
`internal/journalwire/wire.go` contract compatible with the YTT repository.

## Data and privacy

All imports, notes, tags, and analytics remain in the configured local SQLite
database. If configured, Massive receives only a requested symbol and history
interval; the API key remains in `.env` and is never included in browser JSON.
Use `./go.sh backup` for a consistent `VACUUM INTO` SQLite backup. To restore,
stop the app and replace the database file with the backup.

## Charts and MFE/MAE

### Book of Charts

Open **Book of Charts** to save charts you want to remember, even when you did
not trade the ticker. Paste a Polygon Charts URL and enter a tag, or choose
**Enter manually** and enter ticker, date, time, and tag. Existing trade tags
are suggested; typing a new name creates a shared tag when the chart is saved.

The supported [Polygon Charts URL formats](https://github.com/yencarnacion/polygon-charts/blob/main/README.md#url-api-for-deep-links)
include `/api/open-chart/TICKER/YYYY-MM-DD/HHMM`, query-style
`/api/open-chart?ticker=...&date=...&time=...`, and direct `/chart` URLs.
Times accept `HHMM` or `HH:MM`. Date-only URLs save a full-day chart. Pasted
links retain their server address, resolution, and buy/sell marker; manual
entries use **Settings → Polygon Charts URL** with a one-minute chart and buy
marker. Dates and times are the values shown in Polygon Charts, without local
browser timezone conversion.

Filter saved charts by ticker, tag, or date and click **Open chart** to review
one in Polygon Charts. Re-saving the same normalized URL and tag returns the
existing entry. Saving the same chart under another tag creates another entry.
The local SQLite database and normal backups include the book. These are chart
bookmarks, not stored screenshots; opening one requires Polygon Charts.

Tags are shared with trades. Renaming a tag in Settings updates both places.
A tag used by a saved chart is retained when removed from its last trade and
cannot be deleted while the chart references it.

### Trade charts

Click a trade to request local cached one- or five-minute candlesticks. A cache
miss sends only that symbol and its configured historical interval to Massive;
the returned bars and provider-confirmed interval coverage are persisted
locally, so a partial cache is not mistaken for a complete chart. `Calculate MFE / MAE` walks the actual
execution sequence, including scale-ins, partial exits, reversals, commissions,
and fees, and marks the remaining open position at each market event.

When the subscription supplies historical quotes, the preferred path uses
Massive NBBO: bid marks for a long liquidation and ask marks for a short
liquidation. Those results are stored as `source: nbbo`. If quotes are absent
or unusable, it next uses historical trade prints (`source: trade_prints`) and
records that NBBO was unavailable. Aggregate bars are the final fallback and
record `source: aggregates`, `completeness: approximate`, and an explicit
intrabar-order warning. Same-timestamp policy is executions before market marks;
Thinkorswim's second-precision timestamps are called out in stored warnings.

P&L uses weighted-average basis and integer millionths of dollars. Net P&L is
gross realized P&L minus commissions and fees. A win/loss/scratch uses the
configured scratch tolerance. Profit factor is gross wins divided by absolute
gross losses; expectancy uses win probability and mean win/loss; Kelly excludes
scratches and is displayed for analysis only.

## Daily loss analysis

`daily-loss-report` evaluates only positions opened and closed on the same
trading day. A stop is considered reached when realized P&L from earlier exits
plus the current trade's timestamped MAE reaches the requested daily loss.
Later trades are excluded and liquidation is modeled at the limit, before
slippage. The command also searches a configurable range for the highest
historical P&L.

The recommendation is in-sample and should be treated as a rolling diagnostic,
not a guaranteed optimum. A day is excluded when intratrade data is missing.
Days containing simultaneous positions in different symbols are also excluded:
per-trade extrema cannot establish the exact portfolio-level equity path for
overlapping positions. The report identifies both exclusions explicitly and
warns when the best result is at a search boundary.

Enrich the desired period before running the report so every eligible trade
has an intratrade MAE:

```bash
./go.sh enrich -start 2026-01-01 -end 2026-12-31
```

Report a $2,300 daily stop over all imported history and search for the best
historical limit using the default $100 increments:

```bash
./go.sh daily-loss-report -max-daily-loss 2300
```

Analyze a specific date range and restrict the recommendation search to
$2,000–$3,000:

```bash
./go.sh daily-loss-report \
  -start 2026-07-20 \
  -end 2026-08-05 \
  -max-daily-loss 2300 \
  -min-loss 2000 \
  -max-loss 3000 \
  -loss-step 100
```

Dates are inclusive. The main options are:

- `-max-daily-loss`: limit used for the detailed per-day simulation.
- `-start` and `-end`: optional inclusive `YYYY-MM-DD` bounds.
- `-min-loss`, `-max-loss`, and `-loss-step`: recommendation search range.
  A `-max-loss` of `0` automatically includes a conservative no-stop bound.
- `-db`: optional path to a different local SQLite database.

The versioned convenience runner uses a $2,300 detailed limit by default,
passes through additional options, and saves a dated report under the ignored
`local-analysis/` output directory:

```bash
scripts/daily-loss-report.sh \
  -start 2026-07-20 -end 2026-08-05 \
  -min-loss 2000 -max-loss 3000 -loss-step 100
```

## Development

```bash
GOCACHE=/tmp/tale-of-the-tape-cache gofmt -w .
GOCACHE=/tmp/tale-of-the-tape-cache go vet ./...
GOCACHE=/tmp/tale-of-the-tape-cache go test ./...
GOCACHE=/tmp/tale-of-the-tape-cache go test -race ./...
```

See [docs/UPSTREAM.md](docs/UPSTREAM.md), [NOTICE](NOTICE), and
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) for attribution.

## Initial risk and broker stop history

CSV and ZIP imports also retain Thinkorswim **Account Order History**. A stop
condition often occupies a continuation row below a market-order row; both raw
rows, source-file SHA-256, CSV line number, placement time, quantity, stop price,
final status and replacement reference are preserved. Unsupported order blocks
remain available with a warning. Re-importing an already-known file backfills
order evidence instead of skipping it; repeated imports are idempotent.

For existing statements, recover risk without importing executions or rebuilding
trades:

```bash
./go.sh backfill-risk -file import/example-statement.csv
./go.sh backfill-risk -file import/example-statements.zip
```

This additive command refreshes only broker-order evidence and derived risk. It
preserves trade IDs, tags, notes, execution membership and excursion results.

Trade detail displays initial risk, net R and broker stop history. Trade-list and
trade-detail APIs expose `trade.initial_risk` (list items use `initial_risk`);
the detail response also supplies `orders`. Monetary fields remain integer
millionths of dollars, matching other API money fields.

`initial_risk.dollars` is reconstructed from actual opening fills to the first
original protective stop, placed within 60 seconds after entry and before any
exit. Account, symbol, closing side and inventory quantity must match. Missing,
conflicting, late, rejected or replacement-only evidence produces null risk with
an explanation; neither MAE nor an assumed $500 budget fills the gap. The source
order IDs and method version are retained. A separately matched opening limit
order supplies `entry_limit_risk`: risk at the requested limit price, which can
differ from actual-fill risk. Neither value includes fees or slippage.

Later adds do not change the initial-R denominator and are explicitly flagged.
This is first-position risk, not peak campaign exposure. The export gives final
order statuses, not cancellation timestamps or guaranteed parent/fill linkage;
reconstructed risk does not prove that a stop remained active continuously.
Original order observations are retained so improved matching can be audited.

### Dashboard SQN

The dashboard's **System Quality Number (R-based SQN)** uses net P&L divided by
actual-fill initial risk, sample standard deviation and the square root of the
number of risk-covered trades. It requires at least 30 usable risk observations
and nonzero variability. Risk coverage is displayed explicitly; partial samples
are labeled, and missing risk is never replaced by a dollar-based calculation.
The former dollar-based value remains as **Dollar P&L quality (comparison)**.
The API's `system_quality_number` now has this R-based meaning, accompanied by
`sqn_risk_trades`, `sqn_missing_risk_trades`, `average_r`,
`r_standard_deviation`, and `dollar_pnl_quality_number`.

### Reviewing trades in R

Start on **Dashboard → Review in R** with a date range. The overview
shows known-risk coverage, total net R, expectancy (average net R), median R,
average winning/losing R and R-based SQN. Outcome bands are clickable, and the
cumulative curve sums net R by exit date. Unknown-risk trades remain in dollar
statistics; they never become zero-R observations. Days with no known risk are
chart gaps, and partial coverage is labeled.

Review shortcuts open the filtered trade list for losses below −1R, giveback
of at least 1R, trades reaching +2R but closing below +1R, and trades with later
adds. These are investigation prompts, not proof of a rule violation. Opportunity
flags require complete excursion data and positive MFE. Giveback is MFE minus
final net P&L; it is hindsight, not necessarily capturable profit. Neither these
flags nor summary excursions establish whether a breakeven stop would have worked.

The setup/tag table compares coverage, total/average R, SQN and MFE R. **Focus tag**
filters the dashboard and trade list. Tags are user-assigned, may overlap, and
are not inferred setups. Date, symbol, direction and review filters persist across
views and reloads; clear them to restore the broader cohort.

**Trades** adds initial risk, net R, MFE R, MAE R and giveback R, with sorting and
an **Export filtered review CSV** action for the entire selection. Missing values
sort last and export as blanks. Trade detail combines these measures with broker
risk provenance. Calendar day detail includes a whole-day R summary and R columns
in its trade ledger. Approximate excursions carry an ≈ marker and do not generate
opportunity flags. R remains based on the first position's risk after scale-ins,
so inspect the adds flag before comparing differently managed trades.

Read-only API additions: trade records expose `risk_metrics`, and
`GET /api/v1/analytics/r-review` returns coverage, outcome bands, review counts and
daily cumulative R. Shared cohort parameters include `risk_coverage=known|missing`,
`management=adds|no_adds`, `review=loss_beyond_1r|gave_back_1r|reached_2r_closed_below_1r`,
`r_bucket`, `tag_id`, and `untagged=1`. These apply consistently to trades and
analytics. No new database migration or journal rewrite is required.
