package model

import (
	"context"
	"sync"
)

// PriorityQueue delivers its items in priority order, and items of equal
// priority in the order they were pushed: the price updates of one candle must
// not overtake each other.
type PriorityQueue struct {
	sync.Mutex
	length          int
	data            []queued
	next            uint64
	notifyCallbacks []func()
}

type Item interface {
	Less(Item) bool
}

// queued is an item with its arrival number.
type queued struct {
	Item
	seq uint64
}

func (a queued) before(b queued) bool {
	if a.Less(b.Item) {
		return true
	}
	return a.seq < b.seq && !b.Less(a.Item)
}

func NewPriorityQueue(data []Item) *PriorityQueue {
	q := &PriorityQueue{}
	for _, item := range data {
		q.data = append(q.data, queued{item, q.next})
		q.next++
	}
	q.length = len(data)
	if q.length > 0 {
		i := q.length >> 1
		for ; i >= 0; i-- {
			q.down(i)
		}
	}
	return q
}

func (q *PriorityQueue) Push(item Item) {
	q.Lock()
	defer q.Unlock()

	q.data = append(q.data, queued{item, q.next})
	q.next++
	q.length++
	q.up(q.length - 1)

	for _, notify := range q.notifyCallbacks {
		notify()
	}
}

// PopLock returns a channel that delivers the queued items one by one, in
// priority order, as they are pushed. Delivery ends once ctx is cancelled.
func (q *PriorityQueue) PopLock(ctx context.Context) <-chan Item {
	ch := make(chan Item)
	pushed := make(chan struct{}, 1)
	pushed <- struct{}{} // deliver what is already queued

	q.Lock()
	q.notifyCallbacks = append(q.notifyCallbacks, func() {
		select {
		case pushed <- struct{}{}:
		default: // a wake-up is already pending
		}
	})
	q.Unlock()

	// A single sender keeps the items in order.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-pushed:
			}
			for item := q.Pop(); item != nil; item = q.Pop() {
				select {
				case ch <- item:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return ch
}

func (q *PriorityQueue) Pop() Item {
	q.Lock()
	defer q.Unlock()

	if q.length == 0 {
		return nil
	}
	top := q.data[0]
	q.length--
	if q.length > 0 {
		q.data[0] = q.data[q.length]
		q.down(0)
	}
	q.data = q.data[:len(q.data)-1]
	return top.Item
}

func (q *PriorityQueue) Peek() Item {
	q.Lock()
	defer q.Unlock()

	if q.length == 0 {
		return nil
	}
	return q.data[0].Item
}

func (q *PriorityQueue) Len() int {
	q.Lock()
	defer q.Unlock()

	return q.length
}
func (q *PriorityQueue) down(pos int) {
	data := q.data
	halfLength := q.length >> 1
	item := data[pos]
	for pos < halfLength {
		left := (pos << 1) + 1
		right := left + 1
		best := data[left]
		if right < q.length && data[right].before(best) {
			left = right
			best = data[right]
		}
		if !best.before(item) {
			break
		}
		data[pos] = best
		pos = left
	}
	data[pos] = item
}

func (q *PriorityQueue) up(pos int) {
	data := q.data
	item := data[pos]
	for pos > 0 {
		parent := (pos - 1) >> 1
		current := data[parent]
		if !item.before(current) {
			break
		}
		data[pos] = current
		pos = parent
	}
	data[pos] = item
}
