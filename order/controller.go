package order

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rodrigo-brito/ninjabot/exchange"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/storage"

	"github.com/olekukonko/tablewriter"
	log "github.com/sirupsen/logrus"
)

type summary struct {
	Pair             string
	WinLong          []float64
	WinLongPercent   []float64
	WinShort         []float64
	WinShortPercent  []float64
	LoseLong         []float64
	LoseLongPercent  []float64
	LoseShort        []float64
	LoseShortPercent []float64
	Volume           float64

	// Cached values to avoid repeated slice concatenations
	cachedWin         []float64
	cachedWinPercent  []float64
	cachedLose        []float64
	cachedLosePercent []float64
	cacheValid        bool
}

func (s *summary) invalidateCache() {
	s.cacheValid = false
}

func (s *summary) Win() []float64 {
	if !s.cacheValid {
		s.rebuildCache()
	}
	return s.cachedWin
}

func (s *summary) WinPercent() []float64 {
	if !s.cacheValid {
		s.rebuildCache()
	}
	return s.cachedWinPercent
}

func (s *summary) Lose() []float64 {
	if !s.cacheValid {
		s.rebuildCache()
	}
	return s.cachedLose
}

func (s *summary) LosePercent() []float64 {
	if !s.cacheValid {
		s.rebuildCache()
	}
	return s.cachedLosePercent
}

func (s *summary) rebuildCache() {
	s.cachedWin = append(s.WinLong, s.WinShort...)
	s.cachedWinPercent = append(s.WinLongPercent, s.WinShortPercent...)
	s.cachedLose = append(s.LoseLong, s.LoseShort...)
	s.cachedLosePercent = append(s.LoseLongPercent, s.LoseShortPercent...)
	s.cacheValid = true
}

func (s summary) Profit() float64 {
	profit := 0.0
	for _, value := range append(s.Win(), s.Lose()...) {
		profit += value
	}
	return profit
}

func (s summary) SQN() float64 {
	total := float64(len(s.Win()) + len(s.Lose()))
	if total == 0 {
		return 0
	}
	avgProfit := s.Profit() / total
	stdDev := 0.0
	for _, profit := range append(s.Win(), s.Lose()...) {
		stdDev += (profit - avgProfit) * (profit - avgProfit)
	}
	stdDev = math.Sqrt(stdDev / total)
	if stdDev == 0 {
		return 0
	}
	return math.Sqrt(total) * (s.Profit() / total) / stdDev
}

func (s summary) Payoff() float64 {
	avgWin := 0.0
	avgLose := 0.0

	for _, value := range s.WinPercent() {
		avgWin += value
	}

	for _, value := range s.LosePercent() {
		avgLose += value
	}

	if len(s.Win()) == 0 || len(s.Lose()) == 0 || avgLose == 0 {
		return 0
	}

	return (avgWin / float64(len(s.Win()))) / math.Abs(avgLose/float64(len(s.Lose())))
}

func (s summary) ProfitFactor() float64 {
	if len(s.Lose()) == 0 {
		return 0
	}
	profit := 0.0
	for _, value := range s.WinPercent() {
		profit += value
	}

	loss := 0.0
	for _, value := range s.LosePercent() {
		loss += value
	}
	return profit / math.Abs(loss)
}

func (s summary) WinPercentage() float64 {
	if len(s.Win())+len(s.Lose()) == 0 {
		return 0
	}

	return float64(len(s.Win())) / float64(len(s.Win())+len(s.Lose())) * 100
}

func (s summary) String() string {
	tableString := &strings.Builder{}
	table := tablewriter.NewWriter(tableString)
	_, quote := exchange.SplitAssetQuote(s.Pair)
	data := [][]string{
		{"Coin", s.Pair},
		{"Trades", strconv.Itoa(len(s.Lose()) + len(s.Win()))},
		{"Win", strconv.Itoa(len(s.Win()))},
		{"Loss", strconv.Itoa(len(s.Lose()))},
		{"% Win", fmt.Sprintf("%.1f", s.WinPercentage())},
		{"Payoff", fmt.Sprintf("%.3f", s.Payoff())},
		{"Pr.Fact", fmt.Sprintf("%.3f", s.ProfitFactor())},
		{"Profit", fmt.Sprintf("%.4f %s", s.Profit(), quote)},
		{"Volume", fmt.Sprintf("%.4f %s", s.Volume, quote)},
	}
	table.AppendBulk(data)
	table.SetColumnAlignment([]int{tablewriter.ALIGN_LEFT, tablewriter.ALIGN_RIGHT})
	table.Render()
	return tableString.String()
}

func (s summary) SaveReturns(filename string) error {
	file, err := os.Create(filename)
	if err != nil {
		return err
	}
	defer file.Close()

	for _, value := range s.WinPercent() {
		_, err = fmt.Fprintf(file, "%.4f\n", value)
		if err != nil {
			return err
		}
	}

	for _, value := range s.LosePercent() {
		_, err = fmt.Fprintf(file, "%.4f\n", value)
		if err != nil {
			return err
		}
	}
	return nil
}

// ErrBotStopped is returned when an order is created after Controller.Stop.
var ErrBotStopped = errors.New("bot is stopped")

type Status string

const (
	StatusRunning Status = "running"
	StatusStopped Status = "stopped"
	StatusError   Status = "error"
)

type Result struct {
	Pair          string
	ProfitPercent float64
	ProfitValue   float64
	Side          model.SideType
	Duration      time.Duration
	CreatedAt     time.Time
}

type Position struct {
	Side      model.SideType
	AvgPrice  float64
	Quantity  float64
	CreatedAt time.Time
}

// quantityTolerance is the relative difference under which two quantities are
// equal: fees and partial fills leave floating point dust.
const quantityTolerance = 1e-9

func sameQuantity(a, b float64) bool {
	return math.Abs(a-b) <= quantityTolerance*math.Max(a, b)
}

// netFill returns the price and quantity of a filled order after its fee: a buy
// costs more per unit received, a sell brings in less. Price is the executed
// price for stop orders too; exchanges do not always report their stop price.
func netFill(order *model.Order) (price, quantity float64) {
	price = order.Price
	quantity = order.NetQuantity()
	if order.Fee == 0 {
		return price, quantity
	}

	value := price * order.Quantity
	switch {
	case order.Side == model.SideTypeSell:
		value -= order.Fee
	case !order.FeeInBase:
		value += order.Fee
	}
	return value / quantity, quantity
}

// filledAt returns when an order was executed: the last update for orders that
// rested on the book, the creation for those filled at once.
func filledAt(order *model.Order) time.Time {
	if !order.UpdatedAt.IsZero() {
		return order.UpdatedAt
	}
	return order.CreatedAt
}

// Update applies a filled order to the position. An order on the opposite side
// realizes a profit, net of fees, on the quantity it closes; finished reports
// that nothing is left. Any excess opens a position on the order's side.
func (p *Position) Update(order *model.Order) (result *Result, finished bool) {
	price, quantity := netFill(order)

	if p.Side == order.Side {
		p.AvgPrice = (p.AvgPrice*p.Quantity + price*quantity) / (p.Quantity + quantity)
		p.Quantity += quantity
		return nil, false
	}

	gain := price - p.AvgPrice
	if p.Side == model.SideTypeSell {
		gain = -gain // a short profits when the price falls
	}
	order.Profit = gain / p.AvgPrice
	order.ProfitValue = gain * math.Min(p.Quantity, quantity)

	closedAt := filledAt(order)
	result = &Result{
		CreatedAt:     closedAt,
		Pair:          order.Pair,
		Duration:      closedAt.Sub(p.CreatedAt),
		ProfitPercent: order.Profit,
		ProfitValue:   order.ProfitValue,
		Side:          p.Side,
	}

	switch {
	case sameQuantity(p.Quantity, quantity):
		finished = true
	case p.Quantity > quantity:
		p.Quantity -= quantity
	default:
		p.Quantity = quantity - p.Quantity
		p.Side = order.Side
		p.CreatedAt = closedAt
		p.AvgPrice = price
	}
	return result, finished
}

type Controller struct {
	mtx            sync.RWMutex // Use RWMutex for better read concurrency
	updateMtx      sync.Mutex   // serializes updateOrders, so a fill is never settled twice
	ctx            context.Context
	exchange       service.Exchange
	storage        storage.Storage
	orderFeed      *Feed
	notifier       service.Notifier
	Results        map[string]*summary
	lastPrice      map[string]float64
	tickerInterval time.Duration
	finish         chan bool
	status         Status

	position map[string]*Position
}

func NewController(ctx context.Context, exchange service.Exchange, storage storage.Storage,
	orderFeed *Feed) *Controller {

	return &Controller{
		ctx:            ctx,
		storage:        storage,
		exchange:       exchange,
		orderFeed:      orderFeed,
		lastPrice:      make(map[string]float64),
		Results:        make(map[string]*summary),
		tickerInterval: time.Second,
		finish:         make(chan bool),
		position:       make(map[string]*Position),
	}
}

func (c *Controller) SetNotifier(notifier service.Notifier) {
	c.notifier = notifier
}

func (c *Controller) OnCandle(candle model.Candle) {
	c.lastPrice[candle.Pair] = candle.Close
}

// applyToPosition updates the open position of o's pair with a filled order
// and returns the realized result when the order reduces or closes it.
func (c *Controller) applyToPosition(o *model.Order) *Result {
	position, ok := c.position[o.Pair]
	if !ok {
		price, quantity := netFill(o)
		c.position[o.Pair] = &Position{
			AvgPrice:  price,
			Quantity:  quantity,
			CreatedAt: filledAt(o),
			Side:      o.Side,
		}
		return nil
	}

	result, closed := position.Update(o)
	if closed {
		delete(c.position, o.Pair)
	}
	return result
}

// RestorePositions rebuilds the open positions from previously filled orders,
// e.g. when a realtime session resumes, so the next closing order reports its
// realized profit. It does not write to storage, results or the order feed.
func (c *Controller) RestorePositions(orders []model.Order) {
	filled := make([]model.Order, 0, len(orders))
	for _, o := range orders {
		if o.Status == model.OrderStatusTypeFilled {
			filled = append(filled, o)
		}
	}
	sort.SliceStable(filled, func(i, j int) bool {
		if !filled[i].CreatedAt.Equal(filled[j].CreatedAt) {
			return filled[i].CreatedAt.Before(filled[j].CreatedAt)
		}
		return filled[i].ID < filled[j].ID
	})

	c.mtx.Lock()
	defer c.mtx.Unlock()
	for i := range filled {
		c.applyToPosition(&filled[i])
	}
}

func (c *Controller) updatePosition(o *model.Order) {
	result := c.applyToPosition(o)
	if result != nil {
		// Persist the realized profit so it survives a reload from storage
		// (e.g. realtime sessions rebuilt from SQLite).
		if err := c.storage.UpdateOrder(o); err != nil {
			c.notifyError(fmt.Errorf("store order profit: %w", err))
		}

		// TODO: replace by a slice of Result
		summary := c.Results[o.Pair]
		summary.invalidateCache() // Invalidate cache when modifying
		if result.ProfitPercent >= 0 {
			if result.Side == model.SideTypeBuy {
				summary.WinLong = append(summary.WinLong, result.ProfitValue)
				summary.WinLongPercent = append(summary.WinLongPercent, result.ProfitPercent)
			} else {
				summary.WinShort = append(summary.WinShort, result.ProfitValue)
				summary.WinShortPercent = append(summary.WinShortPercent, result.ProfitPercent)
			}
		} else {
			if result.Side == model.SideTypeBuy {
				summary.LoseLong = append(summary.LoseLong, result.ProfitValue)
				summary.LoseLongPercent = append(summary.LoseLongPercent, result.ProfitPercent)
			} else {
				summary.LoseShort = append(summary.LoseShort, result.ProfitValue)
				summary.LoseShortPercent = append(summary.LoseShortPercent, result.ProfitPercent)
			}
		}

		_, quote := exchange.SplitAssetQuote(o.Pair)
		c.notify(fmt.Sprintf(
			"[PROFIT] %f %s (%f %%)\n`%s`",
			result.ProfitValue,
			quote,
			result.ProfitPercent*100,
			c.Results[o.Pair].String(),
		))
	}
}

func (c *Controller) notify(message string) {
	log.Info(message)
	if c.notifier != nil {
		c.notifier.Notify(message)
	}
}

func (c *Controller) notifyError(err error) {
	log.Error(err)
	if c.notifier != nil {
		c.notifier.OnError(err)
	}
}

func (c *Controller) processTrade(order *model.Order) {
	if order.Status != model.OrderStatusTypeFilled {
		return
	}

	// initializer results map if needed
	if _, ok := c.Results[order.Pair]; !ok {
		c.Results[order.Pair] = &summary{Pair: order.Pair}
	}

	// register order volume
	c.Results[order.Pair].Volume += order.Price * order.Quantity

	// update position size / avg price
	c.updatePosition(order)
}

func (c *Controller) updateOrders() {
	c.updateMtx.Lock()
	defer c.updateMtx.Unlock()

	// Fetch orders without holding lock
	orders, err := c.storage.Orders(storage.WithStatusIn(
		model.OrderStatusTypeNew,
		model.OrderStatusTypePartiallyFilled,
		model.OrderStatusTypePendingCancel,
	))
	if err != nil {
		c.notifyError(err)
		return
	}

	// Fills of the same tick reach the position in creation order.
	sort.Slice(orders, func(i, j int) bool { return orders[i].ID < orders[j].ID })

	// For each pending order, check for updates (no lock needed for reads)
	var updatedOrders []model.Order
	for _, order := range orders {
		excOrder, err := c.exchange.Order(order.Pair, order.ExchangeID)
		if err != nil {
			log.WithField("id", order.ExchangeID).Error("orderControler/get: ", err)
			continue
		}

		// no status change
		if excOrder.Status == order.Status {
			continue
		}

		excOrder.ID = order.ID
		err = c.storage.UpdateOrder(&excOrder)
		if err != nil {
			c.notifyError(err)
			continue
		}

		log.Infof("[ORDER %s] %s", excOrder.Status, excOrder)
		updatedOrders = append(updatedOrders, excOrder)
	}

	// Lock only when updating internal state
	c.mtx.Lock()
	for _, processOrder := range updatedOrders {
		c.processTrade(&processOrder)
		c.orderFeed.Publish(processOrder, false)
	}
	c.mtx.Unlock()
}

// UpdateOrders processes the status changes of pending orders right away.
// Backtests call it after every candle: the ticker started by Start runs on
// wall-clock time, so it would see fills long after (or all at the end of) a
// simulated run and attribute them to the wrong position.
func (c *Controller) UpdateOrders() {
	c.updateOrders()
}

func (c *Controller) Status() Status {
	c.mtx.RLock()
	defer c.mtx.RUnlock()
	return c.status
}

// requireRunning rejects new orders after Stop. A controller that was never
// started accepts them: backtests and direct users do not call Start. Callers
// must hold c.mtx.
func (c *Controller) requireRunning() error {
	if c.status == StatusStopped {
		return ErrBotStopped
	}
	return nil
}

func (c *Controller) Start() {
	c.mtx.Lock()
	if c.status == StatusRunning {
		c.mtx.Unlock()
		return
	}
	c.status = StatusRunning
	c.mtx.Unlock()

	go func() {
		ticker := time.NewTicker(c.tickerInterval)
		for {
			select {
			case <-ticker.C:
				c.updateOrders()
			case <-c.finish:
				ticker.Stop()
				return
			}
		}
	}()
	log.Info("Bot started.")
}

// Stop settles the pending fills and rejects new orders until Start is called
// again. Cancel keeps working, so open orders can still be cleaned up.
func (c *Controller) Stop() {
	c.mtx.Lock()
	if c.status != StatusRunning {
		c.mtx.Unlock()
		return
	}
	c.status = StatusStopped
	c.mtx.Unlock()

	c.updateOrders()
	c.finish <- true
	log.Info("Bot stopped.")
}

func (c *Controller) Account() (model.Account, error) {
	return c.exchange.Account()
}

func (c *Controller) Position(pair string) (asset, quote float64, err error) {
	return c.exchange.Position(pair)
}

func (c *Controller) LastQuote(pair string) (float64, error) {
	return c.exchange.LastQuote(c.ctx, pair)
}

func (c *Controller) PositionValue(pair string) (float64, error) {
	asset, _, err := c.exchange.Position(pair)
	if err != nil {
		return 0, err
	}
	c.mtx.RLock()
	price := c.lastPrice[pair]
	c.mtx.RUnlock()
	return asset * price, nil
}

func (c *Controller) Order(pair string, id int64) (model.Order, error) {
	return c.exchange.Order(pair, id)
}

func (c *Controller) CreateOrderOCO(side model.SideType, pair string, size, price, stop,
	stopLimit float64) ([]model.Order, error) {
	c.mtx.Lock()
	defer c.mtx.Unlock()

	if err := c.requireRunning(); err != nil {
		return nil, err
	}

	log.Infof("[ORDER] Creating OCO order for %s", pair)
	orders, err := c.exchange.CreateOrderOCO(side, pair, size, price, stop, stopLimit)
	if err != nil {
		c.notifyError(err)
		return nil, err
	}

	for i := range orders {
		err := c.storage.CreateOrder(&orders[i])
		if err != nil {
			c.notifyError(err)
			return nil, err
		}
		c.orderFeed.Publish(orders[i], true)
	}

	return orders, nil
}

func (c *Controller) CreateOrderLimit(side model.SideType, pair string, size, limit float64) (model.Order, error) {
	c.mtx.Lock()
	defer c.mtx.Unlock()

	if err := c.requireRunning(); err != nil {
		return model.Order{}, err
	}

	log.Infof("[ORDER] Creating LIMIT %s order for %s", side, pair)
	order, err := c.exchange.CreateOrderLimit(side, pair, size, limit)
	if err != nil {
		c.notifyError(err)
		return model.Order{}, err
	}

	err = c.storage.CreateOrder(&order)
	if err != nil {
		c.notifyError(err)
		return model.Order{}, err
	}
	c.orderFeed.Publish(order, true)
	log.Infof("[ORDER CREATED] %s", order)
	return order, nil
}

func (c *Controller) CreateOrderMarketQuote(side model.SideType, pair string, amount float64) (model.Order, error) {
	c.mtx.Lock()
	defer c.mtx.Unlock()

	if err := c.requireRunning(); err != nil {
		return model.Order{}, err
	}

	log.Infof("[ORDER] Creating MARKET %s order for %s", side, pair)
	order, err := c.exchange.CreateOrderMarketQuote(side, pair, amount)
	if err != nil {
		c.notifyError(err)
		return model.Order{}, err
	}

	err = c.storage.CreateOrder(&order)
	if err != nil {
		c.notifyError(err)
		return model.Order{}, err
	}

	// calculate profit
	c.processTrade(&order)
	c.orderFeed.Publish(order, true)
	log.Infof("[ORDER CREATED] %s", order)
	return order, err
}

func (c *Controller) CreateOrderMarket(side model.SideType, pair string, size float64) (model.Order, error) {
	c.mtx.Lock()
	defer c.mtx.Unlock()

	if err := c.requireRunning(); err != nil {
		return model.Order{}, err
	}

	log.Infof("[ORDER] Creating MARKET %s order for %s", side, pair)
	order, err := c.exchange.CreateOrderMarket(side, pair, size)
	if err != nil {
		c.notifyError(err)
		return model.Order{}, err
	}

	err = c.storage.CreateOrder(&order)
	if err != nil {
		c.notifyError(err)
		return model.Order{}, err
	}

	// calculate profit
	c.processTrade(&order)
	c.orderFeed.Publish(order, true)
	log.Infof("[ORDER CREATED] %s", order)
	return order, err
}

func (c *Controller) CreateOrderStop(pair string, size float64, limit float64) (model.Order, error) {
	c.mtx.Lock()
	defer c.mtx.Unlock()

	if err := c.requireRunning(); err != nil {
		return model.Order{}, err
	}

	log.Infof("[ORDER] Creating STOP order for %s", pair)
	order, err := c.exchange.CreateOrderStop(pair, size, limit)
	if err != nil {
		c.notifyError(err)
		return model.Order{}, err
	}

	err = c.storage.CreateOrder(&order)
	if err != nil {
		c.notifyError(err)
		return model.Order{}, err
	}
	c.orderFeed.Publish(order, true)
	log.Infof("[ORDER CREATED] %s", order)
	return order, nil
}

func (c *Controller) Cancel(order model.Order) error {
	c.mtx.Lock()
	defer c.mtx.Unlock()

	log.Infof("[ORDER] Cancelling order for %s", order.Pair)
	err := c.exchange.Cancel(order)
	if err != nil {
		return err
	}

	order.Status = model.OrderStatusTypePendingCancel
	err = c.storage.UpdateOrder(&order)
	if err != nil {
		c.notifyError(err)
		return err
	}
	log.Infof("[ORDER CANCELED] %s", order)
	return nil
}
