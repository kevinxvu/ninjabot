package order

import (
	"sync"

	"github.com/rodrigo-brito/ninjabot/model"
)

type FeedConsumer func(order model.Order)

// Feed delivers orders to subscribers in the order they were published.
type Feed struct {
	queues                map[string]*orderQueue
	SubscriptionsBySymbol map[string][]Subscription
	workers               sync.WaitGroup
}

type Subscription struct {
	onlyNewOrder bool
	consumer     FeedConsumer
}

func NewOrderFeed() *Feed {
	return &Feed{
		queues:                make(map[string]*orderQueue),
		SubscriptionsBySymbol: make(map[string][]Subscription),
	}
}

func (d *Feed) Subscribe(pair string, consumer FeedConsumer, onlyNewOrder bool) {
	if _, ok := d.queues[pair]; !ok {
		d.queues[pair] = newOrderQueue()
	}

	d.SubscriptionsBySymbol[pair] = append(d.SubscriptionsBySymbol[pair], Subscription{
		onlyNewOrder: onlyNewOrder,
		consumer:     consumer,
	})
}

// Publish queues the order without waiting for its consumers, so it is safe to
// call with locks held. Calling it synchronously keeps the updates of an order
// in sequence (NEW always before FILLED).
func (d *Feed) Publish(order model.Order, _ bool) {
	if queue, ok := d.queues[order.Pair]; ok {
		queue.push(order)
	}
}

// Start delivers queued orders in the background until Close.
func (d *Feed) Start() {
	for pair, queue := range d.queues {
		d.workers.Add(1)
		go func() {
			defer d.workers.Done()
			for {
				order, ok := queue.pop()
				if !ok {
					return
				}
				for _, subscription := range d.SubscriptionsBySymbol[pair] {
					subscription.consumer(order)
				}
			}
		}()
	}
}

// Close stops accepting orders and waits until the queued ones are delivered.
func (d *Feed) Close() {
	for _, queue := range d.queues {
		queue.close()
	}
	d.workers.Wait()
}

// orderQueue is an unbounded FIFO queue.
type orderQueue struct {
	mu     sync.Mutex
	ready  *sync.Cond
	orders []model.Order
	closed bool
}

func newOrderQueue() *orderQueue {
	q := &orderQueue{}
	q.ready = sync.NewCond(&q.mu)
	return q
}

func (q *orderQueue) push(order model.Order) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.orders = append(q.orders, order)
	q.ready.Signal()
}

// pop waits for the next order; ok is false once the queue is closed and empty.
func (q *orderQueue) pop() (order model.Order, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.orders) == 0 && !q.closed {
		q.ready.Wait()
	}
	if len(q.orders) == 0 {
		return model.Order{}, false
	}
	order = q.orders[0]
	q.orders = q.orders[1:]
	return order, true
}

func (q *orderQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.ready.Broadcast()
}
