package paperwallet

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/adshao/go-binance/v2/common"

	xch "github.com/rodrigo-brito/ninjabot/exchange"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/tools/log"
)

type assetInfo struct {
	Free float64
	Lock float64
}

type AssetValue struct {
	Time  time.Time
	Value float64
}

type PaperWallet struct {
	sync.Mutex
	ctx           context.Context
	baseCoin      string
	counter       int64
	takerFee      float64
	makerFee      float64
	feesPaid      float64 // in the quote asset of each order
	initialValue  float64
	feeder        service.Feeder
	orders        []model.Order
	pendingOrders map[string][]int // pair -> order indices for fast lookup
	assets        map[string]*assetInfo
	avgShortPrice map[string]float64
	avgLongPrice  map[string]float64
	volume        map[string]float64
	lastCandle    map[string]model.Candle
	firstCandle   map[string]model.Candle
	assetValues   map[string][]AssetValue
	equityValues  []AssetValue
}

func (p *PaperWallet) AssetsInfo(pair string) model.AssetInfo {
	asset, quote := xch.SplitAssetQuote(pair)
	return model.AssetInfo{
		BaseAsset:          asset,
		QuoteAsset:         quote,
		MaxPrice:           math.MaxFloat64,
		MaxQuantity:        math.MaxFloat64,
		StepSize:           0.00000001,
		TickSize:           0.00000001,
		QuotePrecision:     8,
		BaseAssetPrecision: 8,
	}
}

type PaperWalletOption func(*PaperWallet)

func WithPaperAsset(pair string, amount float64) PaperWalletOption {
	return func(wallet *PaperWallet) {
		wallet.assets[pair] = &assetInfo{
			Free: amount,
			Lock: 0,
		}
	}
}

// WithPaperFee charges a fee ratio (0.001 = 0.1%) on every fill: maker for
// limit orders, taker for market and stop orders. Like on Binance spot, buys pay
// it from the asset they receive and sells from the quote.
func WithPaperFee(maker, taker float64) PaperWalletOption {
	return func(wallet *PaperWallet) {
		wallet.makerFee = maker
		wallet.takerFee = taker
	}
}

func WithDataFeed(feeder service.Feeder) PaperWalletOption {
	return func(wallet *PaperWallet) {
		wallet.feeder = feeder
	}
}

func NewPaperWallet(ctx context.Context, baseCoin string, options ...PaperWalletOption) *PaperWallet {
	wallet := PaperWallet{
		ctx:           ctx,
		baseCoin:      baseCoin,
		orders:        make([]model.Order, 0, 100), // Pre-allocate with capacity
		pendingOrders: make(map[string][]int),
		assets:        make(map[string]*assetInfo),
		firstCandle:   make(map[string]model.Candle),
		lastCandle:    make(map[string]model.Candle),
		avgShortPrice: make(map[string]float64),
		avgLongPrice:  make(map[string]float64),
		volume:        make(map[string]float64),
		assetValues:   make(map[string][]AssetValue),
		equityValues:  make([]AssetValue, 0, 1000), // Pre-allocate for equity tracking
	}

	for _, option := range options {
		option(&wallet)
	}

	if wallet.assets[wallet.baseCoin] != nil {
		wallet.initialValue = wallet.assets[wallet.baseCoin].Free
	} else {
		// Calculate initial value from all assets if base coin is not the initial asset
		var total float64
		for _, info := range wallet.assets {
			// For simplicity at initialization, just use the raw amount if it's not base coin.
			// True equity in base coin will be calculated on the first candle update.
			total += info.Free
		}
		wallet.initialValue = total
	}

	log.Info("[SETUP] Using paper wallet")

	// Log all initial assets
	for asset, info := range wallet.assets {
		if info.Free > 0 {
			log.Infof("[SETUP] Initial Asset Configured = %f %s", info.Free, asset)
		}
	}

	return &wallet
}

func (p *PaperWallet) ID() int64 {
	p.counter++
	return p.counter
}

// FeesPaid returns the total trading fees, valued in the quote asset.
func (p *PaperWallet) FeesPaid() float64 {
	p.Lock()
	defer p.Unlock()
	return p.feesPaid
}

// chargeFee records the fee of a filled order and takes it from the wallet.
// inBase selects the asset that pays a buy fee: a buy that covers a short
// receives nothing to pay with, so it uses the quote.
func (p *PaperWallet) chargeFee(order *model.Order, price, rate float64, inBase bool) {
	if rate <= 0 {
		return
	}
	asset, quote := xch.SplitAssetQuote(order.Pair)
	order.Fee = order.Quantity * price * rate
	order.FeeInBase = inBase && order.Side == model.SideTypeBuy
	p.feesPaid += order.Fee
	if order.FeeInBase {
		p.assets[asset].Free -= order.Quantity - order.NetQuantity()
		return
	}
	p.assets[quote].Free -= order.Fee
}

func (p *PaperWallet) Pairs() []string {
	p.Lock()
	defer p.Unlock()

	pairs := make([]string, 0)
	for pair := range p.assets {
		pairs = append(pairs, pair)
	}
	return pairs
}

func (p *PaperWallet) LastQuote(ctx context.Context, pair string) (float64, error) {
	return p.feeder.LastQuote(ctx, pair)
}

// AssetValues returns a copy of the asset's value history, safe to read while
// the wallet keeps processing candles.
func (p *PaperWallet) AssetValues(pair string) []AssetValue {
	p.Lock()
	defer p.Unlock()
	return slices.Clone(p.assetValues[pair])
}

// EquityValues returns a copy of the equity history, safe to read while the
// wallet keeps processing candles.
func (p *PaperWallet) EquityValues() []AssetValue {
	p.Lock()
	defer p.Unlock()
	return slices.Clone(p.equityValues)
}

func (p *PaperWallet) AvgLongPrice(pair string) float64 {
	p.Lock()
	defer p.Unlock()
	if val, ok := p.avgLongPrice[pair]; ok {
		return val
	}
	return 0.0
}

// MaxDrawdown returns the largest relative drop from an equity peak as a ratio
// (-0.25 = -25%) with its start and end time. It returns 0 and zero times
// when the equity never dropped.
func (p *PaperWallet) MaxDrawdown() (float64, time.Time, time.Time) {
	p.Lock()
	defer p.Unlock()
	return p.maxDrawdown()
}

// maxDrawdown is MaxDrawdown for callers that already hold the lock.
func (p *PaperWallet) maxDrawdown() (drawdown float64, start, end time.Time) {
	var peak AssetValue
	for _, point := range p.equityValues {
		if point.Value > peak.Value {
			peak = point
			continue
		}
		if peak.Value <= 0 {
			continue
		}
		if drop := (point.Value - peak.Value) / peak.Value; drop < drawdown {
			drawdown, start, end = drop, peak.Time, point.Time
		}
	}
	return drawdown, start, end
}

func (p *PaperWallet) Summary() {
	p.Lock()
	defer p.Unlock()

	var (
		total        float64
		marketChange float64
		volume       float64
	)

	fmt.Println("----- FINAL WALLET -----")
	for pair := range p.lastCandle {
		asset, quote := xch.SplitAssetQuote(pair)
		assetInfo, ok := p.assets[asset]
		if !ok {
			continue
		}

		quantity := assetInfo.Free + assetInfo.Lock
		value := quantity * p.lastCandle[pair].Close
		if quantity < 0 {
			totalShort := 2.0*p.avgShortPrice[pair]*quantity - p.lastCandle[pair].Close*quantity
			value = math.Abs(totalShort)
		}
		total += value
		marketChange += (p.lastCandle[pair].Close - p.firstCandle[pair].Close) / p.firstCandle[pair].Close
		fmt.Printf("%.4f %s = %.4f %s\n", quantity, asset, total, quote)
	}

	avgMarketChange := marketChange / float64(len(p.lastCandle))

	var baseCoinValue float64
	if p.assets[p.baseCoin] != nil {
		baseCoinValue = p.assets[p.baseCoin].Free + p.assets[p.baseCoin].Lock
	}

	profit := total + baseCoinValue - p.initialValue
	fmt.Printf("%.4f %s\n", baseCoinValue, p.baseCoin)
	fmt.Println()
	maxDrawDown, _, _ := p.maxDrawdown()
	fmt.Println("----- RETURNS -----")
	fmt.Printf("START PORTFOLIO     = %.2f %s\n", p.initialValue, p.baseCoin)
	fmt.Printf("FINAL PORTFOLIO     = %.2f %s\n", total+baseCoinValue, p.baseCoin)
	fmt.Printf("GROSS PROFIT        =  %f %s (%.2f%%)\n", profit, p.baseCoin, profit/p.initialValue*100)
	fmt.Printf("MARKET CHANGE (B&H) =  %.2f%%\n", avgMarketChange*100)
	fmt.Println()
	if p.feesPaid > 0 {
		fmt.Printf("FEES PAID           = %.2f %s\n", p.feesPaid, p.baseCoin)
		fmt.Println()
	}
	fmt.Println("------ RISK -------")
	fmt.Printf("MAX DRAWDOWN = %.2f %%\n", maxDrawDown*100)
	fmt.Println()
	fmt.Println("------ VOLUME -----")
	for pair, vol := range p.volume {
		volume += vol
		fmt.Printf("%s         = %.2f %s\n", pair, vol, p.baseCoin)
	}
	fmt.Printf("TOTAL           = %.2f %s\n", volume, p.baseCoin)
	fmt.Println("-------------------")
}

func (p *PaperWallet) validateFunds(side model.SideType, pair string, amount, value float64, fill bool) error {
	asset, quote := xch.SplitAssetQuote(pair)
	if _, ok := p.assets[asset]; !ok {
		p.assets[asset] = &assetInfo{}
	}

	if _, ok := p.assets[quote]; !ok {
		p.assets[quote] = &assetInfo{}
	}

	funds := p.assets[quote].Free
	if side == model.SideTypeSell {
		if p.assets[asset].Free > 0 {
			funds += p.assets[asset].Free * value
		}

		if funds < amount*value {
			return &xch.OrderError{
				Err:      xch.ErrInsufficientFunds,
				Pair:     pair,
				Quantity: amount,
			}
		}

		lockedAsset := math.Min(math.Max(p.assets[asset].Free, 0), amount) // ignore negative asset amount to lock
		lockedQuote := (amount - lockedAsset) * value

		p.assets[asset].Free -= lockedAsset
		p.assets[quote].Free -= lockedQuote
		if fill {
			p.updateAveragePrice(side, pair, amount, value)
			if lockedQuote > 0 { // entering in short position
				p.assets[asset].Free -= amount
			} else { // liquidating long position
				p.assets[quote].Free += amount * value

			}
		} else {
			p.assets[asset].Lock += lockedAsset
			p.assets[quote].Lock += lockedQuote
		}

		log.Debugf("%s -> LOCK = %f / FREE %f", asset, p.assets[asset].Lock, p.assets[asset].Free)
	} else { // SideTypeBuy
		var liquidShortValue float64
		if p.assets[asset].Free < 0 {
			v := math.Abs(p.assets[asset].Free)
			liquidShortValue = 2*v*p.avgShortPrice[pair] - v*value // liquid price of short position
			funds += liquidShortValue
		}

		amountToBuy := amount
		if p.assets[asset].Free < 0 {
			amountToBuy = amount + p.assets[asset].Free
		}

		if funds < amountToBuy*value {
			return &xch.OrderError{
				Err:      xch.ErrInsufficientFunds,
				Pair:     pair,
				Quantity: amount,
			}
		}

		lockedAsset := math.Min(-math.Min(p.assets[asset].Free, 0), amount) // ignore positive amount to lock
		lockedQuote := (amount-lockedAsset)*value - liquidShortValue

		p.assets[asset].Free += lockedAsset
		p.assets[quote].Free -= lockedQuote

		if fill {
			p.updateAveragePrice(side, pair, amount, value)
			p.assets[asset].Free += amount - lockedAsset
		} else {
			p.assets[asset].Lock += lockedAsset
			p.assets[quote].Lock += lockedQuote
		}
		log.Debugf("%s -> LOCK = %f / FREE %f", asset, p.assets[asset].Lock, p.assets[asset].Free)
	}

	return nil
}

func (p *PaperWallet) updateAveragePrice(side model.SideType, pair string, amount, value float64) {
	actualQty := 0.0
	asset, quote := xch.SplitAssetQuote(pair)

	if p.assets[asset] != nil {
		actualQty = p.assets[asset].Free
	}

	// without previous position
	if actualQty == 0 {
		if side == model.SideTypeBuy {
			p.avgLongPrice[pair] = value
		} else {
			p.avgShortPrice[pair] = value
		}
		return
	}

	// actual long + order buy
	if actualQty > 0 && side == model.SideTypeBuy {
		positionValue := p.avgLongPrice[pair] * actualQty
		p.avgLongPrice[pair] = (positionValue + amount*value) / (actualQty + amount)
		return
	}

	// actual long + order sell
	if actualQty > 0 && side == model.SideTypeSell {
		profitValue := amount*value - math.Min(amount, actualQty)*p.avgLongPrice[pair]
		percentage := profitValue / (amount * p.avgLongPrice[pair])
		log.Infof("PROFIT = %.4f %s (%.2f %%)", profitValue, quote, percentage*100.0) // TODO: store profits

		if amount <= actualQty { // not enough quantity to close the position
			return
		}

		p.avgShortPrice[pair] = value

		return
	}

	// actual short + order sell
	if actualQty < 0 && side == model.SideTypeSell {
		positionValue := p.avgShortPrice[pair] * -actualQty
		p.avgShortPrice[pair] = (positionValue + amount*value) / (-actualQty + amount)

		return
	}

	// actual short + order buy
	if actualQty < 0 && side == model.SideTypeBuy {
		profitValue := math.Min(amount, -actualQty)*p.avgShortPrice[pair] - amount*value
		percentage := profitValue / (amount * p.avgShortPrice[pair])
		log.Infof("PROFIT = %.4f %s (%.2f %%)", profitValue, quote, percentage*100.0) // TODO: store profits

		if amount <= -actualQty { // not enough quantity to close the position
			return
		}

		p.avgLongPrice[pair] = value
	}
}

// HasPendingOrders reports whether any order is waiting to be filled.
func (p *PaperWallet) HasPendingOrders() bool {
	p.Lock()
	defer p.Unlock()
	for _, pending := range p.pendingOrders {
		if len(pending) > 0 {
			return true
		}
	}
	return false
}

func (p *PaperWallet) OnCandle(candle model.Candle) {
	p.Lock()
	defer p.Unlock()

	p.lastCandle[candle.Pair] = candle
	if _, ok := p.firstCandle[candle.Pair]; !ok {
		p.firstCandle[candle.Pair] = candle
	}

	// Use indexed lookup for pending orders - O(1) instead of O(n)
	pendingIndices, hasPending := p.pendingOrders[candle.Pair]
	if !hasPending {
		// Fast path: no pending orders for this pair
		p.updateEquityValues(candle)
		return
	}

	if _, ok := p.volume[candle.Pair]; !ok {
		p.volume[candle.Pair] = 0
	}

	// Process only pending orders for this pair
	completedIndices := make([]int, 0, len(pendingIndices))
	for _, i := range pendingIndices {
		order := p.orders[i]
		if order.Status != model.OrderStatusTypeNew {
			completedIndices = append(completedIndices, i)
			continue
		}

		asset, quote := xch.SplitAssetQuote(order.Pair)
		if order.Side == model.SideTypeBuy && order.Price >= candle.Close {
			if _, ok := p.assets[asset]; !ok {
				p.assets[asset] = &assetInfo{}
			}

			p.volume[candle.Pair] += order.Price * order.Quantity
			p.orders[i].UpdatedAt = candle.Time
			p.orders[i].Status = model.OrderStatusTypeFilled
			completedIndices = append(completedIndices, i)

			// update assets size
			covering := p.assets[asset].Free < 0
			p.updateAveragePrice(order.Side, order.Pair, order.Quantity, order.Price)
			p.assets[asset].Free = p.assets[asset].Free + order.Quantity
			p.assets[quote].Lock = p.assets[quote].Lock - order.Price*order.Quantity
			p.chargeFee(&p.orders[i], order.Price, p.makerFee, !covering)
		}

		if order.Side == model.SideTypeSell {
			var orderPrice float64
			fee := p.makerFee
			if (order.Type == model.OrderTypeLimit ||
				order.Type == model.OrderTypeLimitMaker ||
				order.Type == model.OrderTypeTakeProfit ||
				order.Type == model.OrderTypeTakeProfitLimit) &&
				candle.High >= order.Price {
				if p.stopFillsFirst(order, candle) {
					continue // the stop leg comes later in this loop
				}
				orderPrice = order.Price
			} else if (order.Type == model.OrderTypeStopLossLimit ||
				order.Type == model.OrderTypeStopLoss) &&
				candle.Low <= *order.Stop {
				orderPrice = *order.Stop
				fee = p.takerFee
			} else {
				continue
			}

			// Cancel other orders from same group
			if order.GroupID != nil {
				for j, groupOrder := range p.orders {
					if groupOrder.GroupID != nil && *groupOrder.GroupID == *order.GroupID &&
						groupOrder.ExchangeID != order.ExchangeID {
						p.orders[j].Status = model.OrderStatusTypeCanceled
						p.orders[j].UpdatedAt = candle.Time
						break
					}
				}
			}

			if _, ok := p.assets[quote]; !ok {
				p.assets[quote] = &assetInfo{}
			}

			orderVolume := order.Quantity * orderPrice

			p.volume[candle.Pair] += orderVolume
			p.orders[i].UpdatedAt = candle.Time
			p.orders[i].Status = model.OrderStatusTypeFilled
			completedIndices = append(completedIndices, i)

			// update assets size
			p.updateAveragePrice(order.Side, order.Pair, order.Quantity, orderPrice)
			p.assets[asset].Lock = p.assets[asset].Lock - order.Quantity
			p.assets[quote].Free = p.assets[quote].Free + order.Quantity*orderPrice
			p.chargeFee(&p.orders[i], orderPrice, fee, false)
		}
	}

	// Remove completed orders from pending index
	if len(completedIndices) > 0 {
		p.removeCompletedOrders(candle.Pair, completedIndices)
	}

	p.updateEquityValues(candle)
}

// stopFillsFirst reports whether the stop leg of an OCO takes the candle that
// also reached its take profit. A candle does not tell which level was touched
// first, so the loss is assumed unless it already opened at the take profit.
func (p *PaperWallet) stopFillsFirst(takeProfit model.Order, candle model.Candle) bool {
	if takeProfit.GroupID == nil || candle.Open >= takeProfit.Price {
		return false
	}
	for _, i := range p.pendingOrders[takeProfit.Pair] {
		leg := p.orders[i]
		if leg.GroupID != nil && *leg.GroupID == *takeProfit.GroupID && leg.Stop != nil &&
			leg.Status == model.OrderStatusTypeNew {
			return candle.Low <= *leg.Stop
		}
	}
	return false
}

// removeCompletedOrders removes completed order indices from the pending map
func (p *PaperWallet) removeCompletedOrders(pair string, completedIndices []int) {
	if len(completedIndices) == 0 {
		return
	}

	pending := p.pendingOrders[pair]
	newPending := make([]int, 0, len(pending)-len(completedIndices))
	completedMap := make(map[int]bool, len(completedIndices))
	for _, idx := range completedIndices {
		completedMap[idx] = true
	}

	for _, idx := range pending {
		if !completedMap[idx] {
			newPending = append(newPending, idx)
		}
	}

	if len(newPending) == 0 {
		delete(p.pendingOrders, pair)
	} else {
		p.pendingOrders[pair] = newPending
	}
}

// updateEquityValues calculates and stores equity values for complete candles
func (p *PaperWallet) updateEquityValues(candle model.Candle) {
	if !candle.Complete {
		return
	}

	if candle.Complete {
		var total float64
		for asset, info := range p.assets {
			amount := info.Free + info.Lock
			pair := strings.ToUpper(asset + p.baseCoin)
			if amount < 0 {
				v := math.Abs(amount)
				liquid := 2*v*p.avgShortPrice[pair] - v*p.lastCandle[pair].Close
				total += liquid
			} else {
				total += amount * p.lastCandle[pair].Close
			}

			newValue := amount * p.lastCandle[pair].Close
			if len(p.assetValues[asset]) > 0 && p.assetValues[asset][len(p.assetValues[asset])-1].Time.Equal(candle.Time) {
				p.assetValues[asset][len(p.assetValues[asset])-1].Value = newValue
			} else {
				p.assetValues[asset] = append(p.assetValues[asset], AssetValue{
					Time:  candle.Time,
					Value: newValue,
				})
			}
		}

		baseCoinInfo := p.assets[p.baseCoin]
		var newValue float64
		if baseCoinInfo != nil {
			newValue = total + baseCoinInfo.Lock + baseCoinInfo.Free
		} else {
			newValue = total
		}

		if len(p.equityValues) > 0 && p.equityValues[len(p.equityValues)-1].Time.Equal(candle.Time) {
			p.equityValues[len(p.equityValues)-1].Value = newValue
		} else {
			p.equityValues = append(p.equityValues, AssetValue{
				Time:  candle.Time,
				Value: newValue,
			})
		}
	}
}

func (p *PaperWallet) Account() (model.Account, error) {
	p.Lock()
	defer p.Unlock()
	return p.account(), nil
}

// account is Account for callers that already hold the lock.
func (p *PaperWallet) account() model.Account {
	balances := make([]model.Balance, 0)
	for pair, info := range p.assets {
		balances = append(balances, model.Balance{
			Asset: pair,
			Free:  info.Free,
			Lock:  info.Lock,
		})
	}

	return model.Account{
		Balances: balances,
	}
}

func (p *PaperWallet) Position(pair string) (asset, quote float64, err error) {
	p.Lock()
	defer p.Unlock()

	assetTick, quoteTick := xch.SplitAssetQuote(pair)
	acc := p.account()
	assetBalance, quoteBalance := acc.Balance(assetTick, quoteTick)

	return assetBalance.Free + assetBalance.Lock, quoteBalance.Free + quoteBalance.Lock, nil
}

func (p *PaperWallet) CreateOrderOCO(side model.SideType, pair string,
	size, price, stop, stopLimit float64) ([]model.Order, error) {
	p.Lock()
	defer p.Unlock()

	if size == 0 {
		return nil, xch.ErrInvalidQuantity
	}

	err := p.validateFunds(side, pair, size, price, false)
	if err != nil {
		return nil, err
	}

	groupID := p.ID()
	limitMaker := model.Order{
		ExchangeID: p.ID(),
		CreatedAt:  p.lastCandle[pair].Time,
		UpdatedAt:  p.lastCandle[pair].Time,
		Pair:       pair,
		Side:       side,
		Type:       model.OrderTypeLimitMaker,
		Status:     model.OrderStatusTypeNew,
		Price:      price,
		Quantity:   size,
		GroupID:    &groupID,
		RefPrice:   p.lastCandle[pair].Close,
	}

	stopOrder := model.Order{
		ExchangeID: p.ID(),
		CreatedAt:  p.lastCandle[pair].Time,
		UpdatedAt:  p.lastCandle[pair].Time,
		Pair:       pair,
		Side:       side,
		Type:       model.OrderTypeStopLoss,
		Status:     model.OrderStatusTypeNew,
		Price:      stopLimit,
		Stop:       &stop,
		Quantity:   size,
		GroupID:    &groupID,
		RefPrice:   p.lastCandle[pair].Close,
	}
	// Add orders and update pending index
	orderIdx := len(p.orders)
	p.orders = append(p.orders, limitMaker, stopOrder)
	p.pendingOrders[pair] = append(p.pendingOrders[pair], orderIdx, orderIdx+1)

	return []model.Order{limitMaker, stopOrder}, nil
}

func (p *PaperWallet) CreateOrderLimit(side model.SideType, pair string,
	size float64, limit float64) (model.Order, error) {

	p.Lock()
	defer p.Unlock()

	if size == 0 {
		return model.Order{}, xch.ErrInvalidQuantity
	}

	err := p.validateFunds(side, pair, size, limit, false)
	if err != nil {
		return model.Order{}, err
	}
	order := model.Order{
		ExchangeID: p.ID(),
		CreatedAt:  p.lastCandle[pair].Time,
		UpdatedAt:  p.lastCandle[pair].Time,
		Pair:       pair,
		Side:       side,
		Type:       model.OrderTypeLimit,
		Status:     model.OrderStatusTypeNew,
		Price:      limit,
		Quantity:   size,
	}
	// Add order and update pending index
	orderIdx := len(p.orders)
	p.orders = append(p.orders, order)
	p.pendingOrders[pair] = append(p.pendingOrders[pair], orderIdx)
	return order, nil
}

func (p *PaperWallet) CreateOrderMarket(side model.SideType, pair string, size float64) (model.Order, error) {
	p.Lock()
	defer p.Unlock()

	return p.createOrderMarket(side, pair, size)
}

func (p *PaperWallet) CreateOrderStop(pair string, size float64, limit float64) (model.Order, error) {
	p.Lock()
	defer p.Unlock()

	if size == 0 {
		return model.Order{}, xch.ErrInvalidQuantity
	}

	err := p.validateFunds(model.SideTypeSell, pair, size, limit, false)
	if err != nil {
		return model.Order{}, err
	}

	order := model.Order{
		ExchangeID: p.ID(),
		CreatedAt:  p.lastCandle[pair].Time,
		UpdatedAt:  p.lastCandle[pair].Time,
		Pair:       pair,
		Side:       model.SideTypeSell,
		Type:       model.OrderTypeStopLossLimit,
		Status:     model.OrderStatusTypeNew,
		Price:      limit,
		Stop:       &limit,
		Quantity:   size,
	}
	// Add order and update pending index
	orderIdx := len(p.orders)
	p.orders = append(p.orders, order)
	p.pendingOrders[pair] = append(p.pendingOrders[pair], orderIdx)
	return order, nil
}

func (p *PaperWallet) createOrderMarket(side model.SideType, pair string, size float64) (model.Order, error) {
	if size == 0 {
		return model.Order{}, xch.ErrInvalidQuantity
	}

	asset, _ := xch.SplitAssetQuote(pair)
	covering := p.assets[asset] != nil && p.assets[asset].Free < 0
	err := p.validateFunds(side, pair, size, p.lastCandle[pair].Close, true)
	if err != nil {
		return model.Order{}, err
	}

	if _, ok := p.volume[pair]; !ok {
		p.volume[pair] = 0
	}

	p.volume[pair] += p.lastCandle[pair].Close * size

	order := model.Order{
		ExchangeID: p.ID(),
		CreatedAt:  p.lastCandle[pair].Time,
		UpdatedAt:  p.lastCandle[pair].Time,
		Pair:       pair,
		Side:       side,
		Type:       model.OrderTypeMarket,
		Status:     model.OrderStatusTypeFilled,
		Price:      p.lastCandle[pair].Close,
		Quantity:   size,
	}

	p.chargeFee(&order, order.Price, p.takerFee, !covering)

	p.orders = append(p.orders, order)

	return order, nil
}

func (p *PaperWallet) CreateOrderMarketQuote(side model.SideType, pair string,
	quoteQuantity float64) (model.Order, error) {
	p.Lock()
	defer p.Unlock()

	info := p.AssetsInfo(pair)
	amountStr := strconv.FormatFloat(quoteQuantity/p.lastCandle[pair].Close, 'f', -1, 64)
	minQuantityStr := strconv.FormatFloat(info.MinQuantity, 'f', -1, 64)
	stepSizeStr := strconv.FormatFloat(info.StepSize, 'f', -1, 64)
	quantity := common.AmountToLotSize(amountStr, minQuantityStr, stepSizeStr, info.BaseAssetPrecision)
	quantityFloat, err := strconv.ParseFloat(quantity, 64)
	if err != nil {
		return model.Order{}, err
	}
	return p.createOrderMarket(side, pair, quantityFloat)
}

func (p *PaperWallet) Cancel(order model.Order) error {
	p.Lock()
	defer p.Unlock()

	for i, o := range p.orders {
		if o.ExchangeID == order.ExchangeID {
			p.orders[i].Status = model.OrderStatusTypeCanceled

			// unlock funds
			assset, quote := xch.SplitAssetQuote(o.Pair)
			// we have open long position
			if p.assets[assset].Lock > 0 && o.Side == model.SideTypeSell {
				p.assets[assset].Free += o.Quantity
				p.assets[assset].Lock -= o.Quantity
			} else {
				// we don't have open long position
				if p.assets[assset].Lock == 0 {
					amount := order.Price * order.Quantity
					p.assets[quote].Free += amount
					p.assets[quote].Lock -= amount
				}
			}
		}
	}
	return nil
}

func (p *PaperWallet) Order(_ string, id int64) (model.Order, error) {
	p.Lock()
	defer p.Unlock()

	for _, order := range p.orders {
		if order.ExchangeID == id {
			return order, nil
		}
	}
	return model.Order{}, errors.New("order not found")
}

func (p *PaperWallet) CandlesByPeriod(ctx context.Context, pair, period string,
	start, end time.Time) ([]model.Candle, error) {
	return p.feeder.CandlesByPeriod(ctx, pair, period, start, end)
}

func (p *PaperWallet) CandlesByLimit(ctx context.Context, pair, period string, limit int) ([]model.Candle, error) {
	return p.feeder.CandlesByLimit(ctx, pair, period, limit)
}

func (p *PaperWallet) CandlesSubscription(ctx context.Context, pair, timeframe string) (chan model.Candle, chan error) {
	return p.feeder.CandlesSubscription(ctx, pair, timeframe)
}
