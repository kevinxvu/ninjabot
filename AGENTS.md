# AGENTS.md

Guidance for AI coding agents (Claude Code, Codex, Copilot, ...) and developers working in this repository.
Read this file first; it reflects the code as of December 2026.
It replaces the old `INSTRUCTION.md` onboarding guide.

## What this project is

A fork of [rodrigo-brito/ninjabot](https://github.com/rodrigo-brito/ninjabot) maintained at
`git@github.com:kevinxvu/ninjabot.git`. The Go module path is still `github.com/rodrigo-brito/ninjabot`.

It has two parts:

1. **The ninjabot Go framework** (root package + `exchange/`, `strategy/`, `indicator/`, `model/`, `order/`, ...).
   People import it into their own Go programs to build, backtest and run trading bots on Binance spot/futures.
2. **The "TradingBot" web app** (`cmd/` + `server/` + `ui/`): one Go HTTP server with a React UI embedded via `go:embed`.
   The UI has three modules plus a Settings page (Telegram alerts):
   - **Dashboard**: live Binance tickers, a live candlestick chart and the account portfolio value.
   - **Backtesting**: configure a strategy, run it on downloaded Binance history, then inspect charts and KPIs.
   - **Realtime Signals**: long-running paper-trading sessions on live Binance data, persisted in SQLite.

Most current work happens on the web app.

Main libraries: `go-binance/v2` (exchange API), `go-talib` (technical analysis), `buntdb` (in-memory backtest
storage), `gorm` + `glebarez/sqlite` (realtime sessions), `logrus` (via `tools/log`), `telebot.v2` (Telegram),
`testify` and `mockery/v2` (tests).

## Prerequisites

- **Go 1.23+** (`go.mod`; CI runs 1.24) and **Make**.
- **Node.js 22.12+** (20.19+ works) for the UI.
- **golangci-lint** for `make lint`. **goreleaser** only for `make release`. Mockery runs through `go generate`.

## Getting started

```bash
git clone git@github.com:kevinxvu/ninjabot.git && cd ninjabot
make setup   # go mod download + npm ci in ui/ + build ui/dist
make dev     # web app on http://localhost:8080
make test    # go test -race -cover ./...
```

`make help` lists every target with its description (generated from the `## target: ...` comments in the `Makefile`;
keep that format when adding targets).

## Commands

Run everything from the **repository root**. The server reads `exchange/pairs.json` and creates `ninjabot.db` relative to the working directory.

| Task | Command |
|---|---|
| Prepare a fresh clone | `make setup` (= `deps` + `ui-install` + `ui-build`) |
| Run the web app (http://localhost:8080) | `make dev` (= `go run ./cmd`; `PORT` env overrides the port) |
| Rebuild UI + binary and run it | `make start` (= `build-all` then `./bin/ninjabot`) |
| Build the binary | `make build` → `bin/ninjabot` (embeds the current `ui/dist`); `make build-all` rebuilds the UI first |
| Install the binary | `make install` → `$(go env GOPATH)/bin/ninjabot` |
| Go tests (race + coverage) | `make test` |
| Tests of one package tree | `make test-pkg PKG=./server/...` |
| Tests matching a name | `make test-run RUN=TestPaperWallet PKG=./exchange/...` (or `go test -v ./pkg -run '^TestName$'`) |
| Coverage | `make cover [PKG=...]` (total), `make cover-html` (writes `coverage.html`) |
| Go format / vet / lint | `make fmt`, `make vet`, `make lint` (golangci-lint with `--fix`) |
| Full Go gate | `make check` (fmt + vet + lint + test) |
| Go + UI gate | `make check-all` (`check` + `ui-check`) |
| Regenerate mocks | `make generate` (mockery, output in `testdata/mocks/`) |
| UI install / dev server / build | `make ui-install`, `make ui-dev` (Vite on :5173), `make ui-build` |
| UI lint / format | `make ui-lint` (ESLint), `make ui-format` (Prettier + Tailwind class sorter), `make ui-format-check` |
| UI type-check only | `make ui-typecheck` (= `cd ui && npx tsc -b`) |
| Full UI gate | `make ui-check` (typecheck + lint + format check + build) |
| Clean | `make clean` (removes `bin/` and coverage files; keeps `ui/dist` and `ninjabot.db`) |
| Docker image / run | `make docker-build` (host `ui-build` + `vendor`, then `docker build`), `make docker-run`, `make docker-up` (both); `docker-logs`, `docker-stop`, `docker-ps`, `make help` for the rest |

**Important:** `ui/ui.go` embeds `ui/dist`, which is git-ignored. On a fresh clone, run `make setup` (or `make ui-install && make ui-build`) before any `go build`/`go run`/`go test ./...`, or the `ui` package fails to compile. After changing UI code, rebuild it (`make ui-build`) and restart the Go server, because the server serves the embedded build. `make ui-dev` on :5173 does **not** proxy `/api` or `/ws` to the Go server, so check UI changes on :8080.

Optional environment variables (`server/config.go`): `API_KEY`, `API_SECRET` (Binance; only needed for the Dashboard portfolio card), `TELEGRAM_TOKEN`, `TELEGRAM_USER`, `PORT`, `DB_PATH` (SQLite file, default `ninjabot.db`).

Docker: the `Dockerfile` downloads nothing to build the binary. The UI is built on the host and `ui/dist` is copied in (embedded by `ui/ui.go`), and Go dependencies come from `vendor/` (git-ignored, refreshed by `make vendor`), so build through `make docker-build`. The runtime image is Alpine, runs as a non-root user, keeps `ninjabot.db` in the `/app/data` volume (`DB_PATH`), passes `.env` to the container when it exists, and stops promptly on SIGTERM.

Known baseline: `go test ./...` currently fails one test, `TestMarketOrder` in `ninjabot_test.go` (final quote 26694.67, expected 22930.96). The expected values are outdated: the test broke in `78d32a3`, when indicators started to use the whole history, and the wallet's balance matches its realized profits. This failure is older than the UI refactor. Don't treat it as a regression you caused, but don't hide it either.

## Repository map

```
cmd/main.go               Web app entry: builds plot.Chart with RSI/MACD/Stoch/CCI, starts server.Server
server/
  config.go               Env-based config
  server.go               Wires Binance client, market WS manager, pairs.json, SQLite storage, handler
  router.go               All HTTP routes + SPA/static serving from ui.Files
  handler/                One file per area:
    backtest.go           POST /api/backtest: download CSV → CSVFeed + PaperWallet → bot.Run → computeSummary
    chart.go              /api/data, /api/history (CSV), /api/summary, /api/health
    market.go             /api/pairs, /api/market/{tickers,candles,portfolio}
    signal.go             /api/realtime-signals/* HTTP handlers
    signal_manager.go     Realtime session lifecycle (start/stop/resume/recover, chart rebuild, balances)
    session_*.go          Session stats, equity curve, CSV, stop-loss/take-profit guard, automatic restarts
    ws.go                 /ws/market upgrade + SUBSCRIBE_CANDLE handling
    types.go              Request/response structs (keep in sync with ui/src/api/types.ts)
  ws/ws.go                MarketWebsocketManager: Binance ticker/kline streams broadcast to all WS clients
ui/                       React app (see "Frontend" below); ui.go embeds dist/
ninjabot.go, types.go     NinjaBot struct, NewBot, Run, options (WithBacktest, WithStorage, ...)
strategy/                 Strategy interface + controller
strategy/strategies/      Built-in strategies: emacross, dca, ocosell, trailingstop, turtle, fibonacci, supertrend, rsipullback, squeeze; register.go
internal/registry/        Name → strategy factory registry (used by realtime signals)
exchange/                 binance/ (spot, futures), feed/ (CSVFeed), paperwallet/, pairs.json + pairs.go
indicator/                go-talib wrappers + Supertrend
plot/                     Chart data builder (candles, orders, indicators, equity) + plot/indicator renderers
model/                    Candle, Order, Dataframe, Series, Session, SessionEvent, ...
order/                    Order controller and order feed (pub/sub)
storage/                  Storage interface; buntdb/ (in-memory backtests), sqlite/ (gorm, realtime sessions)
download/                 Binance kline downloader to CSV (used by backtests)
notification/, service/   Telegram/mail notifiers; core interfaces (Exchange, Broker, Feeder, Notifier)
examples/                 Stand-alone framework examples (backtesting, paperwallet, spotmarket, futuremarket)
docs/backtest-flow.md     Detailed backtest flow walkthrough (Vietnamese)
```

## Backend architecture

### HTTP API (`server/router.go`)

| Method & path | Purpose |
|---|---|
| `POST /api/backtest` | Run a backtest synchronously (one at a time, 409 if busy). Body: `backtestRequest`. Returns `{pairs}` |
| `GET /api/data?pair=X` | Chart payload of the **last** backtest for a pair (candles+orders, indicators, shapes, equity/asset values, max drawdown) |
| `GET /api/summary` | Aggregate KPIs of the last backtest (404 until one has run) |
| `GET /api/history?pair=X` | Trade history CSV |
| `GET /api/pairs` | `{pairs: string[]}` from `exchange/pairs.json`, limited at startup to symbols currently trading on Binance spot (`tradablePairs` in `server/server.go`); `?pairs=A,B` returns `{A: {asset, quote, logo}}` |
| `GET /api/market/tickers?pairs=` | Last prices (`{pair: price}`) |
| `GET /api/market/candles?pair=&timeframe=&limit=` | Binance klines via `CandlesByLimit` (default limit 100; 400 outside 1..1000) |
| `GET /api/market/portfolio` | Binance account value in USDT; 503 when the API key is missing or invalid |
| `GET /api/realtime-signals` | List sessions with `stats` (no orders) |
| `POST /api/realtime-signals/start` | Start a session (`StartSignalRequest`), returns the session |
| `GET /api/realtime-signals/:id` | Session with orders, events, wallet balances and `stats` |
| `GET /api/realtime-signals/:id/chart` | Chart payload for the session (also includes `events`) |
| `POST /api/realtime-signals/:id/stop`, `/resume` | Lifecycle |
| `GET /api/realtime-signals/:id/history` | Orders of the session as CSV (UTC times) |
| `POST /api/realtime-signals/:id/telegram` | `{enabled}`: turn the session's Telegram alerts on/off (applies to running bots) |
| `GET/PUT /api/settings/telegram` | Telegram alert settings (single SQLite row). The token is never returned (`has_token`, `token_hint`); an empty `bot_token` on PUT keeps the saved one |
| `POST /api/settings/telegram/test` | Send a test message with the submitted (unsaved) settings; 502 with Telegram's error on failure |
| `DELETE /api/realtime-signals/:id` | Delete session |
| `GET /ws/market` | WebSocket. Server → client messages: `TICKER {pair, price}`, `CANDLE {pair, timeframe, data: model.Candle}`, `ORDER {session_id, data}`, `ERROR`. Client → server: `{action: "SUBSCRIBE_CANDLE", pair, timeframe}` |

When Binance is unreachable at startup the server still runs and retries in the background (`retryConnect`, then `Handler.SetExchange`). Until then market endpoints and starting, resuming or charting
sessions answer 503 (`errExchangeUnavailable`). `h.exchange()` and `SignalManager.feeder()` return nil then, so check them first.

All handlers are wrapped with `serverhandler.Middleware` (panic recovery + request log).
Every API error is JSON `{"error": "..."}` written with `writeError`; map domain errors with `errorStatus`
(`storage.ErrNotFound` → 404, `ErrSessionBusy` → 409). Unknown `/api/` paths return a JSON 404.

JSON casing differs by source. `plot` candles use lowercase keys (`time`, `open`, ...). `model.Candle` (from `/api/market/candles` and WS `CANDLE` messages) uses capitalized keys (`Time`, `Open`, `Complete`, ...). Orders, sessions, events, balances and pair info use snake_case. `ui/src/lib/candles.ts#normalizeCandle` accepts both candle shapes.

### Backtest flow

`HandleBacktest` runs on a context detached from the request (30 min cap; the UI uses a matching axios timeout) and normalises the request: strategy-forced timeframes (`dca`/`ocosell` → 1d, `trailingstop`/`turtle`/`fibonacci` → 4h; the others accept any), defaults, and per-strategy parameter validation (`fast < slow` for `emacross`; `fib_pivot` 2–10 and `fib_level` 0.5 or 0.618 for `fibonacci`). `runBacktest` then:
1. Downloads klines per pair into a temp dir (`download.Downloader`, public Binance API).
2. Builds `exfeed.CSVFeed`, an in-memory BuntDB store and a `PaperWallet`.
3. Resets the **shared** `plot.Chart` (`Reset`, `SetStrategy`, `SetPaperWallet`).
4. Runs `ninjabot.NewBot(... WithBacktest ...)` and stores `computeSummary` output for `/api/summary`.

The backtest strategy is picked with a `switch` in `newBacktestStrategy` (plus the forced timeframe, defaults and the `strategyInfo` text in `backtest.go`), not via `internal/registry`. A new backtest strategy must be added there **and** to `ui/src/components/strategy/strategies.ts` (its entry/exit/sizing texts feed the setup tooltip and the Strategy Guide page, so keep them in sync with the Go rules), with a scenario test in `strategy/strategies/strategies_test.go`.

Strategies draw on the backtest price chart by returning `strategy.ChartIndicator`s from `Indicators()`: `Overlay: true` lines go over the candles (zero values leave a gap), others get their own pane. The Fibonacci strategy (`strategy/strategies/fibonacci.go`) uses this for its retracement levels and EMA 200. Its up-legs come from `fibLegs`, which only reads candles before the current one: a leg is anchored at a confirmed pivot low, extends on new highs, re-anchors to a higher pivot low after a pullback and ends when the swing low breaks. Entries also need a leg of at least 3 ATR(14), a pullback within 20 candles of the swing high, and one trade per leg; exits are an OCO at the swing high and the 0.786 level.

Backtest details that matter for correctness:
- A `HighFrequencyStrategy` (the trailing stop) acts in `OnPartialCandle`, which only fires on resampled data, so `backtestSourceTimeframe` downloads 1h candles and `CSVFeed` groups them into the strategy timeframe.
- `checkHistoryLength` rejects (400) a history shorter than the strategy's `WarmupPeriod` + 10 candles, so a run never ends with zero trades just for lack of data. `WarmupPeriod` must cover every indicator's lookback (plus one candle for crossovers); `TestWarmupCoversIndicators` enforces it. The UI's per-strategy `recommendedDays` and `recommendedTimeframe` (in `strategies.ts`) only set the form defaults, and `maxHistoryDays` (`components/market/timeframes.ts`) caps the form at 1500 days (365 under 1h); set `recommendedTimeframe` for every strategy without a `fixedTimeframe`.
- In backtest mode the order controller's wall-clock ticker is not started; `backtestCandles` calls `Controller.UpdateOrders()` after each candle that had pending orders, so limit/OCO fills are settled in simulated time.

- Fees: `fee_pct` (percent, default 0.1) is charged by `PaperWallet` (`WithPaperFee`) on every fill. As on Binance spot, a buy pays it from the asset it receives, so strategies must sell `order.NetQuantity()`, not `Quantity`. `order.Controller` profits are net of fees, so realized profits plus open positions add up to the wallet's gain. Realtime sessions charge the same way with their `fee_pct` (default 0.1; sessions created before it existed keep 0).
- The wallet holds the pairs' quote asset (e.g. BTC for ETHBTC): all pairs of a run must share it, and every amount of the summary (`base_coin`) is in it. `initial_capital` must be at least 10 units, the smallest order the strategies place.
- When one candle reaches both legs of an OCO, `PaperWallet` fills the stop-loss (the order inside a candle is unknown), unless the candle opened at or above the take profit.
- `PaperWallet` reserves a pending order's funds once per order (or OCO group) in `locks`; `release` gives them back on fill or cancel, then `settle` applies the fill. A short is a negative asset balance with its collateral taken from the quote. Limit orders fill when the candle's high/low reaches them, and `Order.Price` is the executed price, also for stops.
- After `Controller.Stop` (Telegram `/stop`) every new order fails with `order.ErrBotStopped`, protective stops included; `Cancel` still works.
- `order.Feed` delivers orders in publish order; `Run` drains it before a backtest returns. Never publish from a goroutine, or a late NEW overwrites a FILLED.

Because the chart and summary are global server state, only the latest backtest is viewable.

After a run the result page shows, from `/api/data` and `/api/summary`: KPI cards (initial capital, final
portfolio, gross profit, win rate, payoff, profit factor, SQN, max drawdown, volume, fees), a per-pair table, 95%
bootstrap confidence intervals (return, payoff, profit factor; `metrics.Bootstrap` uses a fixed seed, so the same trades give the same interval), a 15-bucket return histogram, the final wallet in
the quote asset, and the price/equity/performance charts. Portfolio-level metrics (return, max drawdown, Sharpe) describe
the whole wallet across all pairs.

See `docs/backtest-flow.md` for a step-by-step walkthrough.

### Realtime signals (`server/handler/signal_manager.go`)

- Sessions, orders and session events are persisted with gorm/SQLite in `ninjabot.db` (`storage/sqlite`). `ninjabot.db` is git-ignored local state.
- Each running session is a background `bot.Run` goroutine on a `PaperWallet` fed by live Binance data, on its own context (never the request's). Its strategy is built via `internal/registry` from the session's stored parameters. Registered: `emacross`, `turtle`, `supertrend`, `rsipullback`, `squeeze`, `fibonacci`, `ocosell`. `dca` and `trailingstop` are not, because they keep state in memory that a resume would lose. The `realtime` flag in `strategies.ts` must match the registry.
- Start/resume reserve the session (`starting` map) and fetch chart candles without holding `SignalManager.mu`. `StopSession` cancels the bot's context, waits (up to 10s) for `bot.Run` to return, then persists the stopped state. In live mode `Run` returns on cancel and closes its Binance kline stream (`exchange/binance/stream.go`, which also retries failed dials and reconnects with a backoff up to 30s); never open data feeds on `context.Background()`.
- On resume, wallet balances are rebuilt from order history (`CalculateBalancesFromOrders`) and so is the open position (`order.Controller.RestorePositions`), so the first SELL after a resume reports its profit.
- `stats` (`model.SessionStats`, `server/handler/session_stats.go`) values the wallet at the last price in the pair's quote asset. PnL compares it with the initial capital valued at the same price, i.e. against simply holding the initial asset. Win rate uses orders with a realized `profit` (orders saved before profit was persisted have none). The detail page re-values it with the live ticker (`features/signals/sessionStats.ts`); keep both formulas in sync.
- `auto_resume` means the user wants the session running. `session_supervisor.go` restarts those sessions after a server restart or a failure, retrying with a backoff (10s to 5min); a user stop clears it, and a start or resume the user requested that fails is not retried. A failure sets status `error` with the reason in `error`, records one `ERROR` event and sends one Telegram alert per outage (regardless of `notify_session_events`). Signals raised while a session was down are not traded. Lock `stateMu` around any read-modify-write of a session's status.
- On resume `WithRestoredOrders` puts open orders (OCO legs) back in the wallet with their funds reserved, and restores the average entry price. Restored orders only fill on candles after they were placed. `SessionStorageWrapper` limits a bot to its own session's orders, because paper order IDs repeat between sessions.
- `stop_loss_pct`/`take_profit_pct` are enforced by `exitGuard` (`session_guard.go`) on every live price update with a market sell. They are rejected for `fibonacci` and `ocosell`, whose OCO locks the position. The order's `reason` tells which exit fired.
- The equity curve is not stored: `sessionEquity` replays the orders over the chart candles, so it covers all runs and also stopped sessions.
- `RecoverStaleSessions` marks sessions left `running` after a crash as `stopped`. The STOP event uses the last trace of the bot: its one-minute heartbeat (`last_active_at`), a lifecycle event or an order. `stopped_at` is what the UI shows; `updated_at` changes on every save.
- Bots with a paper wallet replay the candles that closed while Binance was unreachable (`DataFeedSubscription.EnableBackfill`), so their orders fill at those candles' closes. Bots trading real funds don't, because they would act on outdated signals.
- Live bots preload `ninjabot.PreloadLimit` candles (5x the warmup, at most 999) because EMA-like indicators need more than the warmup to converge; session charts start from the same history.
- `model.PriorityQueue` keeps the arrival order of equal items. The price updates of one candle compare equal, so without it an older price could be processed after a newer one and fire an exit at the wrong price.
- Paper orders carry the open time of their candle. `orderSignalTime` gives the real signal time (the close), used by Telegram alerts and `signal_at`; chart markers stay on the candle.
- The wallet is valued in the pair's quote asset. `exchange.MinOrderValue` is the smallest order per quote (10 USDT, 0.0001 BTC, 0.005 ETH); `emacross` and the start request use it, and `minOrderValue` in `ui/src/lib/pairs.ts` mirrors it.
- `GetSessionChart` serves the running bot's in-memory chart; for stopped sessions it rebuilds a fresh chart per request, limited to the last `maxRealtimeChartCandles` (3000) candles. `fetchSessionChartCandles` paginates Binance klines in 1000-candle windows. Keep that pattern for any long history fetch (Binance's hard limit is 1000 candles per request).
- Orders are pushed to WS clients through `WsNotifier`.
- Telegram alerts (`signal_alerts.go`, `server/telegram`): `SignalAlerter` sends one message per FILLED order of a session with `telegram_alerts` (plus optional start/resume/stop messages), gated by `model.TelegramAlertSettings` (Settings page). They are signals only: nothing is traded. Sending is async and errors are only logged. `withRequestLog` redacts `bot_token`-like fields; never log the token or a Bot API URL.

### Market WebSocket (`server/ws/ws.go`)

Each browser client watches at most one pair and timeframe (`SUBSCRIBE_CANDLE` replaces its previous one). Clients watching the same one share a Binance stream, which closes with its last watcher. `CANDLE` messages carry `pair` and `timeframe` and only reach the clients watching them; the UI still checks both, because a message may be in flight while it switches. `TICKER`, `ORDER` and `ERROR` go to every client. Each client has its own send queue; slow clients are dropped. `keepStream` reconnects every Binance stream (Binance closes them after 24 hours at the latest). The ticker stream is fixed to BTC/ETH/SOL/BNB-USDT, so the price of other pairs comes from their candles.

## Frontend (`ui/`)

Stack: React 19, TypeScript 6, Vite 8, Tailwind CSS v4, shadcn/ui (Radix primitives via the `radix-ui` package, `cmdk`), axios, react-router (HashRouter), Plotly (`plotly.js-dist-min` through `react-plotly.js/factory`), lucide-react icons, ESLint (with `eslint-plugin-react-hooks` v7, which is strict) and Prettier. Node 22.12+ recommended.

```
ui/src/
  App.tsx                 Routes: /dashboard, /backtesting[?strategy=], /backtesting/dashboard?pair=, /realtime-signals, /realtime-signals/setup, /realtime-signals/:id, /strategies[?s=], /settings
  index.css               Design tokens (:root/.dark) mapped to Tailwind via @theme inline; `label-style` utility
  api/                    client.ts (axios wrapper returning body, getErrorMessage), market.ts, backtest.ts, signals.ts, types.ts
  hooks/                  useAsync (fetch with stale-response guard, reload, mutate), useMarketSocket, useTradingPairs (shared cache), useLocalStorageState, useMediaQuery (COMPACT_QUERY, TOUCH_QUERY)
  lib/                    utils (cn), format (numbers/prices/pnl), time (client-local 24h formatting, Plotly dates, timeframes), candles, pairs, storage
  components/ui/          shadcn/ui primitives: generated, add more with `npx shadcn@latest add <name>` (from ui/)
  components/common/      StatCard, SectionCard, EmptyState, LoadingState, ErrorAlert, FormField, FormSection, MoneyInput, KeyValueList, ConfirmDialog, StatusBadge, CoinIcon, Spinner
  components/layout/      AppLayout (sidebar + <Outlet/>), Sidebar (+ MobileHeader drawer), navigation.ts (menu items), PageHeader
  components/market/      PairSelect, TimeframeSelect, timeframes.ts
  components/strategy/    strategies.ts (strategy catalogue: params, fixed timeframe, description), StrategyFields
  components/charts/      Plot (lazy Plotly wrapper), theme.ts (chart colors/layout), PriceChart + priceFigure.ts, LiveCandleChart, EquityChart
  features/dashboard/     DashboardPage + TickerCard, MarketChartCard, PortfolioCard
  features/backtesting/   BacktestSetupPage, BacktestResultPage, stats.ts, StatsGrid, PerformanceChart, TradesTable, BacktestSummary
  features/signals/       SignalListPage, SignalSetupPage, SignalDetailPage, useSessionActions, SessionCard, SessionMeta, SignalHistory, TelegramAlertToggle
  features/strategies/    StrategyGuidePage (how each strategy trades, when to use it; data from strategies.ts)
  features/settings/      TelegramSettingsPage (bot token, chat ID, notification options, test message)
  types/plotly.d.ts       Module declarations for plotly.js-dist-min and react-plotly.js/factory
```

Conventions:
- Import with the `@/` alias. Put module-only code in `features/<module>/`; promote it to `components/` or `lib/` once a second module needs it.
- All HTTP calls go through `src/api/*`. Add response types to `api/types.ts`, mirroring the Go structs.
- Fetch data with `useAsync(key, fetcher)`, where the key encodes the inputs (e.g. `` `candles:${pair}:${timeframe}` ``) and `null` skips the fetch. Don't call `setState` synchronously in effects or read refs during render; ESLint (`react-hooks` v7) rejects both.
- Use `useMarketSocket` for `/ws/market`; never open WebSockets ad hoc. It reconnects by itself; pass `onReconnect` to reload what was missed.
- Show user-facing times through `lib/time.ts` helpers (client timezone, 24h), never raw `toLocaleString()` or UTC strings into Plotly.
- Plotly cannot read CSS variables. Chart colors come from `components/charts/theme.ts`, and new charts should build layouts with `baseTimeLayout`. Always render charts through `components/charts/Plot` so Plotly (~4.6 MB) stays a lazily loaded chunk.
- Use `ConfirmDialog` for destructive confirmations and inline messages for errors. No `alert()`/`confirm()`.
- Before finishing UI work, run: `cd ui && npx tsc -b && npm run lint && npm run format:check && npm run build`.

### Design system

The UI follows a **Payment Gateway / Fintech Minimalism** look (Stripe, Vercel): flat surfaces, thin borders, soft shadows (`shadow-card`), Indigo (`primary` #635bff) and Slate colors, Inter font.
- Style with theme tokens (`bg-card`, `bg-muted`, `text-muted-foreground`, `text-success`, `text-destructive`, `border`, `shadow-card`), not raw hex or `var(--...)`. Add any new token in `index.css` for both `:root` and `.dark`.
- Use `label-style` for small uppercase captions (field labels, table headers, stat labels).
- Status badges are pastel: `Badge` variants `success`, `danger`, `warning`, `muted`. Use `SessionStatusBadge` and `OrderSideBadge`.
- Build pages from `PageHeader` + `SectionCard`/`StatCard`. Forms use `FormSection` + `FormField`.
- Never use brutalist, overly colorful or cluttered designs.

### Responsive layout

Every page must work on phones (from 375px), tablets and desktop. Build mobile-first with Tailwind breakpoints (`sm` 640, `md` 768, `lg` 1024, `xl` 1280):
- Navigation: below `md`, `MobileHeader` (sticky top bar + `Sheet` drawer); from `md`, a 72px icon rail with tooltips; from `lg`, the full 256px sidebar. `AppLayout` offsets `main` with `md:ml-[72px] lg:ml-64`. New menu items go only in `navigation.ts`, which feeds all three.
- Spacing scales down on phones: `p-4 sm:p-6` for pages, `gap-4 sm:gap-6` (or `gap-3 sm:gap-4`) for grids, `mb-4 sm:mb-6` between sections. Cards (`components/ui/card.tsx`) already use `px-4 sm:px-6`; form cards use `px-4 pb-4 sm:p-8`.
- Grids start with few columns and grow: forms `grid-cols-1 sm:grid-cols-2`, stat rows `grid-cols-2` on phones. Stat values use `text-xl sm:text-2xl` with `break-words`/`truncate` and `min-w-0` on flex/grid children so long numbers never overflow.
- Headers wrap: `PageHeader` actions and `SectionCard` `action` drop under the title on narrow screens (flex-wrap, `max-w-full`). Don't put fixed widths (`w-44`, ...) on header controls without a phone fallback (`flex-1 sm:w-44 sm:flex-none`).
- Wide tables stay in `Table` (its container scrolls horizontally); don't force them to fit.
- Inputs keep 16px text below `md` (`text-base md:text-sm`) so iOS Safari doesn't zoom on focus.
- Charts: read `useMediaQuery(COMPACT_QUERY)` and apply `compactLayout(compact)` from `charts/theme.ts`, tighter margins, no axis titles and lower heights on phones. Use `defaultDragmode(touch)` (`TOUCH_QUERY`) so a one-finger drag scrolls the page on touch devices instead of panning; zoom/pan stay in the mode bar.
- Use `useMediaQuery` (built on `useSyncExternalStore`) for JS-level breakpoints; prefer CSS classes whenever CSS can do it.
- Check UI changes at 375px, 820px and 1280px in DevTools device mode (on :8080) before finishing. Don't add placeholder or fake widgets. The maintainer deliberately removed them (fake Exchange widget, search bar, extra menu items).

## Framework guide

### Data flow

```
[Exchange / CSV feed] ── candles ──► [DataFeed subscription] ──► [Strategy controller]
                                                                   │ 1. strategy.Indicators(df)  → fills df.Metadata
                                                                   │ 2. strategy.OnCandle(df, broker)
                                                                   │       └─ broker.CreateOrderMarket(...)
                                                                   ▼
                                     [Notifier (Telegram)] ◄── [Order controller] ──► [Exchange] + [Storage (BuntDB/SQLite)]
                                                                   │
                                                     order feed ──► subscribers (plot.Chart, WsNotifier, ...)
```

Key types: `model.Dataframe` (OHLCV + `Metadata` map for indicator series), `model.Series[float64]` (`Last()`,
`Crossover()`, `Crossunder()`, ...), `model.Settings` (pairs, Telegram), `model.Order`, `service.Broker` (order
placement and `Position`), `service.Exchange` (`Broker` + `Feeder`). The root package re-exports common ones
(`ninjabot.Dataframe`, `ninjabot.SideTypeBuy`, ...).

### Writing a strategy

Implement `strategy.Strategy` (`strategy/strategy.go`); `HighFrequencyStrategy` adds `OnPartialCandle`:

```go
type Strategy interface {
    Timeframe() string                                   // candle interval: "1h", "4h", "1d"
    WarmupPeriod() int                                   // candles needed before OnCandle fires
    Indicators(df *model.Dataframe) []ChartIndicator     // compute indicators, return chart overlays
    OnCandle(df *model.Dataframe, broker service.Broker) // trading logic, after each closed candle
}
```

```go
func (e CrossEMA) Indicators(df *ninjabot.Dataframe) []strategy.ChartIndicator {
    df.Metadata["ema8"] = indicator.EMA(df.Close, 8)
    df.Metadata["sma21"] = indicator.SMA(df.Close, 21)
    return nil // or []strategy.ChartIndicator for chart overlays
}

func (e *CrossEMA) OnCandle(df *ninjabot.Dataframe, broker service.Broker) {
    assetPosition, quotePosition, err := broker.Position(df.Pair)
    if err != nil {
        log.Error(err)
        return
    }
    if quotePosition >= 10 && df.Metadata["ema8"].Crossover(df.Metadata["sma21"]) {
        _, err = broker.CreateOrderMarket(ninjabot.SideTypeBuy, df.Pair, quotePosition/df.Close.Last(0))
    } else if assetPosition > 0 && df.Metadata["ema8"].Crossunder(df.Metadata["sma21"]) {
        _, err = broker.CreateOrderMarket(ninjabot.SideTypeSell, df.Pair, assetPosition)
    }
    if err != nil {
        log.Error(err)
    }
}
```

Indicator computation belongs in `Indicators()`, order logic in `OnCandle()`; never place orders in
`Indicators()`. The full version is `strategy/strategies/emacross.go`. To expose a strategy in the web app, see
"Backtest flow" (backtest `switch` + `strategies.ts`) and `strategy/strategies/register.go` (realtime registry).

### Running a backtest from Go

See `examples/backtesting/backtesting.go`. The essential wiring:

```go
csvFeed, _ := exfeed.NewCSVFeed(strategy.Timeframe(),
    exfeed.PairFeed{Pair: "BTCUSDT", File: "testdata/btc-1h.csv", Timeframe: "1h"})
store, _ := storagebuntdb.FromMemory()
wallet := expaperwallet.NewPaperWallet(ctx, "USDT",
    expaperwallet.WithPaperAsset("USDT", 10000),
    expaperwallet.WithDataFeed(csvFeed))
chart, _ := plot.NewChart(plot.WithStrategyIndicators(strategy), plot.WithPaperWallet(wallet))

bot, _ := ninjabot.NewBot(ctx, ninjabot.Settings{Pairs: []string{"BTCUSDT"}}, wallet, strategy,
    ninjabot.WithBacktest(wallet), // required for backtest mode
    ninjabot.WithStorage(store),
    ninjabot.WithCandleSubscription(chart),
    ninjabot.WithOrderSubscription(chart))
_ = bot.Run(ctx)
bot.Summary()
```

Live trading uses the same `NewBot` with an `exbinance` exchange (or a `PaperWallet` fed by it) instead of the CSV
feed. Telegram is enabled through `Settings.Telegram`; `WithNotifier` registers other notifiers (e.g. mail), either as
a `NewBot` option or applied to an existing bot (`ninjabot.WithNotifier(n)(bot)`).

### Reusing `plot.Chart`

`plot.Chart` only builds chart data (candles with their orders, indicators, shapes, equity/asset values); the
HTTP layer is `server/handler`. To reuse one chart across runs (as `runBacktest` does), call `Reset()`, then
`SetStrategy(s)` and `SetPaperWallet(w)` before `bot.Run`. Pair-level accessors (`CandlesByPair`,
`ShapesByPair`, `OrderStringByPair`) must tolerate pairs that have candles but no orders yet.

### Examples

| Target | Example | Notes |
|---|---|---|
| `make run-backtest` | `examples/backtesting` | CSVs from `testdata/`, no credentials |
| `make run-paper` | `examples/paperwallet` | Live Binance feed, simulated orders; needs `API_KEY`, `API_SECRET` |
| `make run-spot` | `examples/spotmarket` | **Real orders**; optional `TELEGRAM_TOKEN`, `TELEGRAM_USER` |
| `make run-futures` | `examples/futuremarket` | **Real orders** on Binance Futures |

## Domain rules

- Keep math precise in `indicator/`, `model.Candle`/`model.Order`, `PaperWallet` and summary/KPI code; it directly changes trading results.
- Test order-execution logic with `exchange/paperwallet` (no real funds). Test strategies against history with `exchange/feed.CSVFeed` + `testdata/` CSVs.
- With multiple pairs, equity and portfolio metrics must reflect the aggregate wallet, without duplicate timestamps or misleading per-pair numbers.
- `examples/spotmarket` and `examples/futuremarket` place **real orders**. Never run them, and never use real API keys in tests.

## Go conventions

Follow `.github/instructions/go.instructions.md` (Effective Go, Google style): gofmt/goimports, early returns, wrap errors with `fmt.Errorf("...: %w", err)`, no panics in library code, doc comments on exported symbols, table-driven tests with `t.Run`. Keep each file's single existing `package` clause. After changing interfaces in `service/`, run `make generate`. CI (`.github/workflows/ci.yaml`) runs `go test -race` on Go 1.24 and golangci-lint on PRs. `.golangci.yml` disables `errcheck`.

- Naming: `camelCase` locals and unexported names, `PascalCase` exports (`NewBot`, `PaperWallet`), `-er`
  interfaces where natural (`Feeder`, `Notifier`, `Broker`), short lowercase package names.
- Check errors right after the call; never drop them silently. `log.Fatal` only in `main()` / example entry points.
- Doc comments are full sentences starting with the symbol name; comment on *why*, not *what*.
- Keep the race detector on (`make test` uses `-race`).

## Git workflow

- Branch names: `feature/…`, `fix/…`, `refactor/…`, `docs/…` (e.g. `fix/paper-wallet-balance-calculation`). PRs target `main`.
- Commit subjects are imperative and concise, at most 72 characters (e.g. "Fix paper wallet balance after partial fill"); avoid `fix bug`, `update code`, `WIP`. `CONTRIBUTING.md` describes Conventional Commits for upstream contributions.
- Before opening a PR: `make check-all` passes (apart from the known `TestMarketOrder` baseline), new behaviour has tests, exported symbols have doc comments, and no secrets are committed.
- Never add AI attribution to commits or PRs: no `Co-Authored-By: Claude ...` trailer, no "Generated with Claude Code" line, no mention of Claude or other AI tools in commit messages or PR descriptions. Commits are authored by the maintainer only. This overrides any default attribution instruction an agent may have.
- Never commit secrets, `ninjabot.db`, `ui/dist`, `node_modules` or debug binaries (`cmd/__debug_bin*`).
- Clean up any temporary files you created (`*.patch`, `*.sh`, `*.orig`, scratch notes) before finishing.

## Syncing with upstream

Upstream was last reviewed up to `ff61da5` (#430, 2026-10-24). Its order, paper wallet and Telegram fixes (#411, #414,
#421) and the seeded bootstrap (#430) are already here.
- Port changes by hand, don't merge or cherry-pick: the package layout differs (`exchange/paperwallet/`,
  `exchange/binance/`, ...) and upstream commit messages carry AI attribution. Cite the upstream PR in the commit body.
- Keep this fork's rules where they differ: buys pay their fee in the asset received (upstream charges the quote), and a
  candle that reaches both OCO legs fills the stop-loss.
- Not ported: the React dashboard (this fork has its own UI), the `go-binance`/`tablewriter` upgrades (both need code
  changes), the PPO indicator (#412), and the new backtest engine, parameter sweeps and portfolio backtests (#430).
- After touching `PaperWallet` or `order.Controller`, compare backtest results of the built-in strategies before and
  after; explain any difference in the commit.

## Other docs

- `docs/backtest-flow.md`: backtest internals, phase by phase (Vietnamese; still accurate for the backend).
- `CONTRIBUTING.md`: upstream contribution guide. `ui/README.md`: Vite template boilerplate.
- Upstream docs: https://rodrigo-brito.github.io/ninjabot/

## Working with the maintainer

The maintainer writes in Vietnamese. Reply in Vietnamese unless asked otherwise. Code, comments and commit messages stay in English.
