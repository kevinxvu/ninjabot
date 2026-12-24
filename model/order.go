package model

import (
	"fmt"
	"time"
)

type SideType string
type OrderType string
type OrderStatusType string

// OrderReason is what triggered a protective exit.
type OrderReason string

const (
	OrderReasonStopLoss   OrderReason = "stop_loss"
	OrderReasonTakeProfit OrderReason = "take_profit"
)

var (
	SideTypeBuy  SideType = "BUY"
	SideTypeSell SideType = "SELL"

	OrderTypeLimit           OrderType = "LIMIT"
	OrderTypeMarket          OrderType = "MARKET"
	OrderTypeLimitMaker      OrderType = "LIMIT_MAKER"
	OrderTypeStopLoss        OrderType = "STOP_LOSS"
	OrderTypeStopLossLimit   OrderType = "STOP_LOSS_LIMIT"
	OrderTypeTakeProfit      OrderType = "TAKE_PROFIT"
	OrderTypeTakeProfitLimit OrderType = "TAKE_PROFIT_LIMIT"

	OrderStatusTypeNew             OrderStatusType = "NEW"
	OrderStatusTypePartiallyFilled OrderStatusType = "PARTIALLY_FILLED"
	OrderStatusTypeFilled          OrderStatusType = "FILLED"
	OrderStatusTypeCanceled        OrderStatusType = "CANCELED"
	OrderStatusTypePendingCancel   OrderStatusType = "PENDING_CANCEL"
	OrderStatusTypeRejected        OrderStatusType = "REJECTED"
	OrderStatusTypeExpired         OrderStatusType = "EXPIRED"
)

type Order struct {
	ID         int64           `db:"id" json:"id" gorm:"primaryKey,autoIncrement"`
	ExchangeID int64           `db:"exchange_id" json:"exchange_id"`
	Pair       string          `db:"pair" json:"pair"`
	Side       SideType        `db:"side" json:"side"`
	Type       OrderType       `db:"type" json:"type"`
	Status     OrderStatusType `db:"status" json:"status"`
	Price      float64         `db:"price" json:"price"`
	Quantity   float64         `db:"quantity" json:"quantity"`

	CreatedAt time.Time `db:"created_at" json:"created_at"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`

	// Fee is the trading fee valued in the quote asset. FeeInBase means it was
	// taken from the bought asset, as Binance does on buys.
	Fee       float64 `db:"fee" json:"fee"`
	FeeInBase bool    `db:"fee_in_base" json:"fee_in_base"`

	SessionID string `db:"session_id" json:"session_id" gorm:"index"`

	// OCO Orders only
	Stop    *float64 `db:"stop" json:"stop"`
	GroupID *int64   `db:"group_id" json:"group_id"`

	// Internal use (Plot)
	RefPrice    float64 `json:"ref_price" gorm:"-"`
	Profit      float64 `json:"profit"`
	ProfitValue float64 `json:"profit_value"`
	Candle      Candle  `json:"-" gorm:"-"`

	// SignalAt is when a realtime signal was raised or filled. Paper orders carry
	// the open time of their candle, up to a whole timeframe earlier.
	SignalAt *time.Time `json:"signal_at,omitempty"`
	// Reason tells why a realtime order closed a position, when it was not the
	// strategy's own exit signal.
	Reason OrderReason `json:"reason,omitempty"`
}

// NetQuantity returns the base asset quantity the order moved in the wallet: a
// buy that pays its fee in the base asset receives less than Quantity.
func (o Order) NetQuantity() float64 {
	if !o.FeeInBase || o.Price == 0 {
		return o.Quantity
	}
	return o.Quantity - o.Fee/o.Price
}

func (o Order) String() string {
	return fmt.Sprintf("[%s] %s %s | ID: %d, Type: %s, %f x $%f (~$%.f)",
		o.Status, o.Side, o.Pair, o.ID, o.Type, o.Quantity, o.Price, o.Quantity*o.Price)
}
