package exchange

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidQuantity   = errors.New("invalid quantity")
	ErrInsufficientFunds = errors.New("insufficient funds or locked")
	ErrInvalidAsset      = errors.New("invalid asset")
	ErrOrderNotFound     = errors.New("order not found")
	// ErrOrderNotOpen is returned when canceling an order already filled or canceled.
	ErrOrderNotOpen = errors.New("order is not open")
)

type OrderError struct {
	Err      error
	Pair     string
	Quantity float64
}

func (o *OrderError) Error() string {
	return fmt.Sprintf("order error: %v", o.Err)
}

// Unwrap exposes the cause to errors.Is.
func (o *OrderError) Unwrap() error {
	return o.Err
}
