package model

import "time"

type Session struct {
	ID            string  `json:"id" gorm:"primaryKey"`
	Type          string  `json:"type"`   // "REALTIME_SIGNAL"
	Status        string  `json:"status"` // "running", "stopped", "error"
	Pair          string  `json:"pair"`
	Strategy      string  `json:"strategy"`
	Timeframe     string  `json:"timeframe"`
	InitialAsset  string  `json:"initial_asset"`
	InitialAmount float64 `json:"initial_amount"`
	FastPeriod    int     `json:"fast_period"`
	SlowPeriod    int     `json:"slow_period"`
	FibPivot      int     `json:"fib_pivot"`
	FibLevel      float64 `json:"fib_level"`
	// FeePct is the trading fee per order in percent (0.1 = 0.1%).
	FeePct float64 `json:"fee_pct"`
	// StopLossPct and TakeProfitPct close a position once the price moved that
	// many percent from the average entry; 0 disables them.
	StopLossPct   float64 `json:"stop_loss_pct"`
	TakeProfitPct float64 `json:"take_profit_pct"`
	// AutoResume means the user wants the session running: the server restarts
	// it after a restart or a failure. Stopping the session clears it.
	AutoResume bool `json:"auto_resume"`
	// Error is why the bot failed, empty while it runs.
	Error string `json:"error"`
	// TelegramAlerts sends a Telegram message for each signal of the session.
	TelegramAlerts bool      `json:"telegram_alerts"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// StoppedAt is when the bot last stopped; nil while it runs.
	StoppedAt *time.Time `json:"stopped_at"`
	// LastActiveAt is refreshed while the bot runs, so a session interrupted by
	// a crash can tell when it stopped.
	LastActiveAt *time.Time     `json:"-"`
	Orders       []Order        `json:"orders" gorm:"foreignKey:SessionID"`
	Events       []SessionEvent `json:"events" gorm:"foreignKey:SessionID"`

	// Dynamically populated via API if running
	Balances []Balance `json:"balances,omitempty" gorm:"-"`
	// Stats is computed by the API from the orders, balances and current price.
	Stats *SessionStats `json:"stats,omitempty" gorm:"-"`
}

// SessionStats summarizes a session's performance in the pair's quote asset.
// Value fields are nil when the current price is unknown.
type SessionStats struct {
	Quote        string   `json:"quote"`
	CurrentPrice *float64 `json:"current_price"`
	// InitialValue is the initial capital valued at the current price, so PnL
	// measures the strategy against simply holding the initial asset.
	InitialValue *float64 `json:"initial_value"`
	CurrentValue *float64 `json:"current_value"`
	PnL          *float64 `json:"pnl"`
	// PnLPct is the PnL as a percentage of InitialValue (5 means +5%).
	PnLPct *float64 `json:"pnl_pct"`
	// Trades counts filled orders; ClosedTrades those with a realized profit.
	Trades       int `json:"trades"`
	ClosedTrades int `json:"closed_trades"`
	Wins         int `json:"wins"`
	// Fees is the total of the trading fees paid.
	Fees float64 `json:"fees"`
	// WinRate is Wins/ClosedTrades as a ratio, nil without closed trades.
	WinRate *float64 `json:"win_rate"`
}
