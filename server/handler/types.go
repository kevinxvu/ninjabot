package handler

import "time"

// backtestRequest holds parameters for POST /api/backtest.
type backtestRequest struct {
	Pairs          string  `json:"pairs"`
	Timeframe      string  `json:"timeframe"`
	Days           int     `json:"days"`
	InitialCapital float64 `json:"initial_capital"`
	// FeePct is the trading fee per order in percent; nil means defaultFeePct.
	FeePct       *float64 `json:"fee_pct"`
	Strategy     string   `json:"strategy"`
	FastPeriod   int      `json:"fast_period"`
	SlowPeriod   int      `json:"slow_period"`
	DCAInterval  int      `json:"dca_interval"`
	DCABuyAmount float64  `json:"dca_buy_amount"`
	FibPivot     int      `json:"fib_pivot"`
	FibLevel     float64  `json:"fib_level"`
}

type backtestResponse struct {
	Pairs []string `json:"pairs,omitempty"`
	Error string   `json:"error,omitempty"`
}

type summaryStat struct {
	StrategyInfo    string         `json:"strategy_info"`
	BaseCoin        string         `json:"base_coin"`
	InitialCapital  float64        `json:"initial_capital"`
	FinalPortfolio  float64        `json:"final_portfolio"`
	GrossProfit     float64        `json:"gross_profit"`
	GrossProfitPct  float64        `json:"gross_profit_pct"`
	MaxDrawdownPct  float64        `json:"max_drawdown_pct"`
	TotalTrades     int            `json:"total_trades"`
	TotalWins       int            `json:"total_wins"`
	TotalLosses     int            `json:"total_losses"`
	TotalProfit     float64        `json:"total_profit"`
	TotalVolume     float64        `json:"total_volume"`
	TotalFees       float64        `json:"total_fees"`
	WinRate         float64        `json:"win_rate"`
	AvgPayoff       float64        `json:"avg_payoff"`
	AvgProfitFactor float64        `json:"avg_profit_factor"`
	AvgSQN          float64        `json:"avg_sqn"`
	Pairs           []pairStat     `json:"pairs"`
	ReturnBuckets   []returnBucket `json:"return_buckets"`
	FinalAssets     []assetBalance `json:"final_assets"`
	BaseBalance     float64        `json:"base_balance"`
}

type pairStat struct {
	Pair          string  `json:"pair"`
	Trades        int     `json:"trades"`
	Win           int     `json:"win"`
	Loss          int     `json:"loss"`
	WinPct        float64 `json:"win_pct"`
	Payoff        float64 `json:"payoff"`
	ProfitFactor  float64 `json:"profit_factor"`
	SQN           float64 `json:"sqn"`
	Profit        float64 `json:"profit"`
	Volume        float64 `json:"volume"`
	CIReturnMean  float64 `json:"ci_return_mean"`
	CIReturnLower float64 `json:"ci_return_lower"`
	CIReturnUpper float64 `json:"ci_return_upper"`
	CIPayoffMean  float64 `json:"ci_payoff_mean"`
	CIPayoffLower float64 `json:"ci_payoff_lower"`
	CIPayoffUpper float64 `json:"ci_payoff_upper"`
	CIPFMean      float64 `json:"ci_pf_mean"`
	CIPFLower     float64 `json:"ci_pf_lower"`
	CIPFUpper     float64 `json:"ci_pf_upper"`
	AvgEntryPrice float64 `json:"avg_entry_price"`
}

type returnBucket struct {
	Label string  `json:"label"`
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Count int     `json:"count"`
	Pct   float64 `json:"pct"`
}

// assetBalance is an asset valued in USDT, or in the quote asset of the pairs
// for backtest summaries.
type assetBalance struct {
	Asset     string  `json:"asset"`
	ValueUSDT float64 `json:"value_usdt"`
}

// PairInfo describes a trading pair from exchange/pairs.json. The file uses
// capitalized keys; encoding/json matches them case-insensitively.
type PairInfo struct {
	Asset string `json:"asset"`
	Quote string `json:"quote"`
	Logo  string `json:"logo,omitempty"`
}

// PortfolioResponse is the response body for GET /api/market/portfolio.
type PortfolioResponse struct {
	TotalValueUSDT float64        `json:"total_value_usdt"`
	Assets         []assetBalance `json:"assets"`
}

// sessionTelegramRequest is the body of POST /api/realtime-signals/:id/telegram.
type sessionTelegramRequest struct {
	Enabled bool `json:"enabled"`
}

// telegramSettingsRequest is the body of PUT /api/settings/telegram and
// POST /api/settings/telegram/test. An empty BotToken keeps the saved one.
type telegramSettingsRequest struct {
	Enabled             bool   `json:"enabled"`
	BotToken            string `json:"bot_token"`
	ChatID              string `json:"chat_id"`
	NotifyBuy           bool   `json:"notify_buy"`
	NotifySell          bool   `json:"notify_sell"`
	NotifySessionEvents bool   `json:"notify_session_events"`
	Silent              bool   `json:"silent"`
}

// telegramSettingsResponse never includes the bot token, only a masked hint.
type telegramSettingsResponse struct {
	Enabled             bool       `json:"enabled"`
	HasToken            bool       `json:"has_token"`
	TokenHint           string     `json:"token_hint"`
	ChatID              string     `json:"chat_id"`
	NotifyBuy           bool       `json:"notify_buy"`
	NotifySell          bool       `json:"notify_sell"`
	NotifySessionEvents bool       `json:"notify_session_events"`
	Silent              bool       `json:"silent"`
	UpdatedAt           *time.Time `json:"updated_at"`
}
