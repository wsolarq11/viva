package app

import "errors"

var (
	ErrDeliveryClosed     = errors.New("app: delivery is not running")
	ErrDeliveryFull       = errors.New("app: delivery capacity is exhausted")
	ErrCompletionCanceled = errors.New("app: completion was canceled")
)

// Completion is a one-use right to publish a terminal update. Reserve acquires
// its capacity before the producer starts. Publishing never needs more capacity;
// the right remains charged until the callback returns (including a panic), or
// Cancel revokes an update that has not begun. A revoked right is never reused.
// It is safe to use from any goroutine.
type Completion struct {
	delivery *Delivery
	fn       func()
	state    uint8
	done     chan struct{}
	err      error
}

const (
	completionReserved uint8 = iota
	completionQueued
	completionRunning
	completionFinished
)

// Reserve atomically obtains count terminal rights from the same PostLimit
// budget as ordinary Post updates. Unpublished, queued and executing rights all
// count. Latest snapshots have their separately bounded registered places.
// Failure acquires nothing. Reserve the final shutdown right before admitting
// other work, and reserve all rights of a protocol together before starting it.
// The loop must already be bound. Reservation does not start or join producers.
func (d *Delivery) Reserve(count int) ([]*Completion, error) {
	if count <= 0 || count > PostLimit {
		return nil, errors.New("app: completion count must be between 1 and PostLimit")
	}
	if d == nil {
		return nil, ErrDeliveryClosed
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.wake == nil {
		return nil, ErrDeliveryClosed
	}
	if count > PostLimit-d.ordinary-len(d.completions) {
		return nil, ErrDeliveryFull
	}
	if d.completions == nil {
		d.completions = make(map[*Completion]struct{})
	}
	result := make([]*Completion, count)
	for i := range result {
		c := &Completion{delivery: d, done: make(chan struct{})}
		d.completions[c] = struct{}{}
		result[i] = c
	}
	return result, nil
}

// Publish queues the callback exactly once. False means this right was already
// published, revoked, or terminated with its loop. No callback will start for a
// right whose Done closed with an error. Inspect Done/Err for asynchronous loop
// failure even after Publish returned true. Publish is not a producer join.
func (c *Completion) Publish(update func()) bool {
	if c == nil || c.delivery == nil || update == nil {
		return false
	}
	d := c.delivery
	d.mu.Lock()
	if d.closed || c.state != completionReserved {
		d.mu.Unlock()
		return false
	}
	c.fn, c.state = update, completionQueued
	if len(d.queue) >= PostLimit {
		d.compact()
	}
	d.queue = append(d.queue, postEntry{completion: c})
	post, needed := d.takeWake()
	d.mu.Unlock()
	if needed {
		post(d.drain)
	}
	return true
}

// Cancel permanently revokes a right whose callback has not started, drops its
// captured result, and returns capacity. False means it is executing or ended.
func (c *Completion) Cancel() bool {
	if c == nil || c.delivery == nil {
		return false
	}
	d := c.delivery
	d.mu.Lock()
	defer d.mu.Unlock()
	if c.state >= completionRunning {
		return false
	}
	c.finishLocked(ErrCompletionCanceled)
	return true
}

// Done closes after consumption, revocation, or loop termination. It says
// nothing about whether the producer has returned or stopped writing.
func (c *Completion) Done() <-chan struct{} { return c.done }

// Err is nil after consumption, otherwise the revocation or loop failure. Read
// it after Done closes; before that nil also means the right is still pending.
func (c *Completion) Err() error {
	c.delivery.mu.Lock()
	defer c.delivery.mu.Unlock()
	return c.err
}

func (c *Completion) finishLocked(err error) {
	if c.state == completionFinished {
		return
	}
	c.state, c.fn, c.err = completionFinished, nil, err
	delete(c.delivery.completions, c)
	close(c.done)
}

func (d *Delivery) beginEntry(entry postEntry) func() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	if c := entry.completion; c != nil {
		if c.state != completionQueued {
			return nil
		}
		c.state = completionRunning
		fn := c.fn
		c.fn = nil
		return func() {
			defer func() { d.mu.Lock(); c.finishLocked(nil); d.mu.Unlock() }()
			fn()
		}
	}
	if entry.fn == nil {
		return nil
	}
	if entry.latest != nil {
		if entry.latest.released {
			return nil
		}
	} else {
		d.ordinary--
	}
	return entry.fn
}
