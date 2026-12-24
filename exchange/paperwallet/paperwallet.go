package paperwallet

import (
	"cmp"
	"context"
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

// orderLock is what a pending order (or OCO group) reserves until it fills or
// is canceled.
type orderLock struct {
	asset float64 // sold out of a long position
	quote float64 // pays a buy, or is the collateral of a short entry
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
	ordersByID    map[int64]int        // exchange ID -> index in orders
	pendingOrders map[string][]int     // pair -> order indices for fast lookup
	locks         map[int64]*orderLock // order or OCO group ID -> reserved funds
	restored      map[int64]bool       // exchange IDs of orders from a previous run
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

// WithRestoredOrders continues the orders of a previous run: open orders reserve
// their funds and wait for a fill again, and filled ones restore the average
// entry price. It does not change the balances, so set those of the end of that
// run with WithPaperAsset before this option.
func WithRestoredOrders(orders []model.Order) PaperWalletOption {
	return func(wallet *PaperWallet) {
		wallet.restoreOrders(orders)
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
		ordersByID:    make(map[int64]int),
		pendingOrders: make(map[string][]int),
		locks:         make(map[int64]*orderLock),
		restored:      make(map[int64]bool),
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

func (p *PaperWallet) restoreOrders(orders []model.Order) {
	orders = slices.Clone(orders)
	slices.SortStableFunc(orders, func(a, b model.Order) int {
		if c := a.UpdatedAt.Compare(b.UpdatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})

	held := make(map[string]float64)
	pending := make(map[int64][]model.Order)
	keys := make([]int64, 0)
	for _, order := range orders {
		// New orders must not reuse the ID of a restored one.
		p.counter = max(p.counter, order.ExchangeID, lockKey(order))

		switch order.Status {
		case model.OrderStatusTypeFilled:
			quantity := held[order.Pair]
			if order.Side == model.SideTypeBuy {
				p.avgLongPrice[order.Pair] = (p.avgLongPrice[order.Pair]*quantity + order.Price*order.Quantity) /
					(quantity + order.Quantity)
				held[order.Pair] = quantity + order.NetQuantity()
				continue
			}
			held[order.Pair] = quantity - order.Quantity
			if held[order.Pair] <= order.Quantity*quantityDust {
				held[order.Pair], p.avgLongPrice[order.Pair] = 0, 0
			}
		case model.OrderStatusTypeNew:
			key := lockKey(order)
			if pending[key] == nil {
				keys = append(keys, key)
			}
			pending[key] = append(pending[key], order)
		}
	}

	for _, key := range keys {
		legs := pending[key]
		price := 0.0
		for _, leg := range legs {
			price = max(price, leg.Price)
			p.addOrder(leg)
			p.restored[leg.ExchangeID] = true
		}
		p.reserve(key, legs[0].Side, legs[0].Pair, legs[0].Quantity, price)
	}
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

// quantityDust is the relative size under which a leftover balance is only
// floating point noise.
const quantityDust = 1e-9

// ensureAssets creates the missing balance entries of a pair.
func (p *PaperWallet) ensureAssets(pair string) (asset, quote *assetInfo) {
	assetTick, quoteTick := xch.SplitAssetQuote(pair)
	for _, tick := range []string{assetTick, quoteTick} {
		if _, ok := p.assets[tick]; !ok {
			p.assets[tick] = &assetInfo{}
		}
	}
	return p.assets[assetTick], p.assets[quoteTick]
}

// splitFill divides an order in the part that closes the opposite position and
// the part that opens a new one.
func splitFill(side model.SideType, position, amount float64) (closing, opening float64) {
	if side == model.SideTypeBuy {
		position = -position
	}
	closing = math.Min(math.Max(position, 0), amount)
	opening = amount - closing
	if opening <= amount*quantityDust {
		return amount, 0
	}
	return closing, opening
}

// checkFunds verifies that the wallet can afford an order.
//
// A short is a negative asset balance backed by collateral: entering takes
// price*quantity from the quote, and closing gives back 2*avg - price per unit
// (collateral plus profit). Only the part of an order that opens a position
// needs quote.
func (p *PaperWallet) checkFunds(side model.SideType, pair string, amount, price float64) error {
	asset, quote := p.ensureAssets(pair)
	closing, opening := splitFill(side, asset.Free, amount)

	funds := quote.Free
	if side == model.SideTypeBuy && closing > 0 {
		funds += closing * (2*p.avgShortPrice[pair] - price)
	}
	if funds < opening*price {
		return &xch.OrderError{
			Err:      xch.ErrInsufficientFunds,
			Pair:     pair,
			Quantity: amount,
		}
	}
	return nil
}

// reserve locks the funds of a pending order under key. The part of a buy that
// covers a short is paid by the short itself, so it reserves nothing.
func (p *PaperWallet) reserve(key int64, side model.SideType, pair string, amount, price float64) {
	asset, quote := p.ensureAssets(pair)
	closing, opening := splitFill(side, asset.Free, amount)

	lock := &orderLock{quote: opening * price}
	if side == model.SideTypeSell {
		lock.asset = closing
	}
	asset.Free -= lock.asset
	asset.Lock += lock.asset
	quote.Free -= lock.quote
	quote.Lock += lock.quote
	p.locks[key] = lock

	log.Debugf("%s -> LOCK = %f / FREE %f", pair, asset.Lock, asset.Free)
}

// release gives the funds reserved under key back. It does nothing when they
// were already released.
func (p *PaperWallet) release(key int64, pair string) {
	lock, ok := p.locks[key]
	if !ok {
		return
	}
	delete(p.locks, key)

	asset, quote := p.ensureAssets(pair)
	asset.Lock -= lock.asset
	asset.Free += lock.asset
	quote.Lock -= lock.quote
	quote.Free += lock.quote
}

// settle applies a fill at price to the free balances and charges its fee. The
// caller has checked the funds and released the order's reservation.
func (p *PaperWallet) settle(order *model.Order, price, feeRate float64) {
	asset, quote := p.ensureAssets(order.Pair)
	covering := asset.Free < 0
	closing, opening := splitFill(order.Side, asset.Free, order.Quantity)

	// Reads the position held before the fill.
	p.updateAveragePrice(order.Side, order.Pair, order.Quantity, price)

	if order.Side == model.SideTypeSell {
		asset.Free -= order.Quantity
		quote.Free += closing*price - opening*price // proceeds minus collateral
	} else {
		asset.Free += order.Quantity
		quote.Free += closing*(2*p.avgShortPrice[order.Pair]-price) - opening*price
	}
	if closing > 0 && math.Abs(asset.Free) <= order.Quantity*quantityDust {
		asset.Free = 0
	}

	p.volume[order.Pair] += order.Quantity * price
	p.chargeFee(order, price, feeRate, !covering)

	log.Debugf("%s -> LOCK = %f / FREE %f", order.Pair, asset.Lock, asset.Free)
}

// lockKey is the ID under which an order's funds are reserved: the legs of an
// OCO share one reservation.
func lockKey(order model.Order) int64 {
	if order.GroupID != nil {
		return *order.GroupID
	}
	return order.ExchangeID
}

// addOrder stores an order, indexing it for the next candles while it is open.
func (p *PaperWallet) addOrder(order model.Order) {
	idx := len(p.orders)
	p.orders = append(p.orders, order)
	p.ordersByID[order.ExchangeID] = idx
	if order.Status == model.OrderStatusTypeNew {
		p.pendingOrders[order.Pair] = append(p.pendingOrders[order.Pair], idx)
	}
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
		closed := math.Min(amount, actualQty)
		profitValue := closed * (value - p.avgLongPrice[pair])
		percentage := profitValue / (closed * p.avgLongPrice[pair])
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
		closed := math.Min(amount, -actualQty)
		profitValue := closed * (p.avgShortPrice[pair] - value)
		percentage := profitValue / (closed * p.avgShortPrice[pair])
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

	// Process only pending orders for this pair
	completedIndices := make([]int, 0, len(pendingIndices))
	for _, i := range pendingIndices {
		order := p.orders[i]
		if order.Status != model.OrderStatusTypeNew {
			completedIndices = append(completedIndices, i)
			continue
		}

		// A resumed bot first replays recent history, which must not fill an
		// order placed after it.
		if p.restored[order.ExchangeID] && !candle.Time.After(order.CreatedAt) {
			continue
		}

		price, ok := fillPrice(order, candle)
		if !ok || p.stopFillsFirst(order, candle) {
			continue
		}

		// Cancel the other legs of the group
		if order.GroupID != nil {
			p.cancelGroup(*order.GroupID, order.ExchangeID, candle.Time)
		}

		p.release(lockKey(order), order.Pair)
		filled := &p.orders[i]
		filled.UpdatedAt = candle.Time
		filled.Status = model.OrderStatusTypeFilled
		filled.Price = price
		p.settle(filled, price, p.feeRate(order.Type))
		completedIndices = append(completedIndices, i)
	}

	// Remove completed orders from pending index
	if len(completedIndices) > 0 {
		p.removeCompletedOrders(candle.Pair, completedIndices)
	}

	p.updateEquityValues(candle)
}

// feeRate returns the maker fee for orders that rest on the book, and the taker
// fee for market and triggered stop orders.
func (p *PaperWallet) feeRate(orderType model.OrderType) float64 {
	if isLimit(orderType) {
		return p.makerFee
	}
	return p.takerFee
}

// isLimit reports whether an order type fills at its own price.
func isLimit(orderType model.OrderType) bool {
	switch orderType {
	case model.OrderTypeLimit, model.OrderTypeLimitMaker,
		model.OrderTypeTakeProfit, model.OrderTypeTakeProfitLimit:
		return true
	}
	return false
}

// fillPrice reports whether the candle fills a pending order, and at which
// price. A buy limit rests below the market and a buy stop above it; sells
// mirror them.
func fillPrice(order model.Order, candle model.Candle) (float64, bool) {
	if isLimit(order.Type) {
		if order.Side == model.SideTypeBuy {
			return order.Price, candle.Low <= order.Price
		}
		return order.Price, candle.High >= order.Price
	}
	if order.Stop == nil {
		return 0, false
	}
	if order.Side == model.SideTypeBuy {
		return *order.Stop, candle.High >= *order.Stop
	}
	return *order.Stop, candle.Low <= *order.Stop
}

// stopFillsFirst reports whether the stop leg of an OCO takes the candle that
// also reached its take profit. A candle does not tell which level was touched
// first, so the loss is assumed unless it already opened at the take profit.
func (p *PaperWallet) stopFillsFirst(takeProfit model.Order, candle model.Candle) bool {
	if takeProfit.GroupID == nil || !isLimit(takeProfit.Type) {
		return false
	}
	opened := candle.Open >= takeProfit.Price
	if takeProfit.Side == model.SideTypeBuy {
		opened = candle.Open <= takeProfit.Price
	}
	if opened {
		return false
	}
	for _, i := range p.pendingOrders[takeProfit.Pair] {
		leg := p.orders[i]
		if leg.GroupID != nil && *leg.GroupID == *takeProfit.GroupID && !isLimit(leg.Type) &&
			leg.Status == model.OrderStatusTypeNew {
			_, touched := fillPrice(leg, candle)
			return touched
		}
	}
	return false
}

// cancelGroup cancels the open orders of an OCO group, except the one given.
func (p *PaperWallet) cancelGroup(groupID, except int64, at time.Time) {
	for i := range p.orders {
		order := &p.orders[i]
		if order.GroupID != nil && *order.GroupID == groupID && order.ExchangeID != except &&
			order.Status == model.OrderStatusTypeNew {
			order.Status = model.OrderStatusTypeCanceled
			order.UpdatedAt = at
		}
	}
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

	// Both legs share one reservation. A buy may fill at the higher stop.
	reservePrice := price
	if side == model.SideTypeBuy {
		reservePrice = math.Max(price, stop)
	}
	if err := p.checkFunds(side, pair, size, reservePrice); err != nil {
		return nil, err
	}

	groupID := p.ID()
	p.reserve(groupID, side, pair, size, reservePrice)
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
	p.addOrder(limitMaker)
	p.addOrder(stopOrder)

	return []model.Order{limitMaker, stopOrder}, nil
}

func (p *PaperWallet) CreateOrderLimit(side model.SideType, pair string,
	size float64, limit float64) (model.Order, error) {

	p.Lock()
	defer p.Unlock()

	if size == 0 {
		return model.Order{}, xch.ErrInvalidQuantity
	}

	if err := p.checkFunds(side, pair, size, limit); err != nil {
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
	p.reserve(order.ExchangeID, order.Side, pair, size, limit)
	p.addOrder(order)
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

	if err := p.checkFunds(model.SideTypeSell, pair, size, limit); err != nil {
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
	p.reserve(order.ExchangeID, order.Side, pair, size, limit)
	p.addOrder(order)
	return order, nil
}

func (p *PaperWallet) createOrderMarket(side model.SideType, pair string, size float64) (model.Order, error) {
	if size == 0 {
		return model.Order{}, xch.ErrInvalidQuantity
	}

	price := p.lastCandle[pair].Close
	if err := p.checkFunds(side, pair, size, price); err != nil {
		return model.Order{}, err
	}

	order := model.Order{
		ExchangeID: p.ID(),
		CreatedAt:  p.lastCandle[pair].Time,
		UpdatedAt:  p.lastCandle[pair].Time,
		Pair:       pair,
		Side:       side,
		Type:       model.OrderTypeMarket,
		Status:     model.OrderStatusTypeFilled,
		Price:      price,
		Quantity:   size,
	}

	p.settle(&order, price, p.takerFee)
	p.addOrder(order)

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

// Cancel cancels an open order and releases its funds. Canceling a leg of an
// OCO cancels the whole group, as exchanges do. It fails with ErrOrderNotOpen
// when the order was already filled or canceled.
func (p *PaperWallet) Cancel(order model.Order) error {
	p.Lock()
	defer p.Unlock()

	idx, ok := p.ordersByID[order.ExchangeID]
	if !ok {
		return xch.ErrOrderNotFound
	}
	target := &p.orders[idx]
	if target.Status != model.OrderStatusTypeNew {
		return &xch.OrderError{Err: xch.ErrOrderNotOpen, Pair: target.Pair, Quantity: target.Quantity}
	}

	now := p.lastCandle[target.Pair].Time
	target.Status = model.OrderStatusTypeCanceled
	target.UpdatedAt = now
	if target.GroupID != nil {
		p.cancelGroup(*target.GroupID, target.ExchangeID, now)
	}
	p.release(lockKey(*target), target.Pair)
	return nil
}

func (p *PaperWallet) Order(_ string, id int64) (model.Order, error) {
	p.Lock()
	defer p.Unlock()

	if idx, ok := p.ordersByID[id]; ok {
		return p.orders[idx], nil
	}
	return model.Order{}, xch.ErrOrderNotFound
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
