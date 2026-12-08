package mobile

import (
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sync"
	"time"

	"leaflet/locales"
)

type queue struct {
	mu     sync.Mutex
	wake   *sync.Cond
	fns    []func()
	closed bool
}

func newQueue() *queue {
	q := &queue{}
	q.wake = sync.NewCond(&q.mu)
	go q.run()
	return q
}

func (q *queue) run() {
	for {
		q.mu.Lock()
		for len(q.fns) == 0 && !q.closed {
			q.wake.Wait()
		}
		if len(q.fns) == 0 {
			q.mu.Unlock()
			return
		}
		fn := q.fns[0]
		q.fns[0] = nil
		q.fns = q.fns[1:]
		q.mu.Unlock()
		q.call(fn)
	}
}

func (q *queue) call(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("mobile: %v\n%s", r, debug.Stack())
		}
	}()
	fn()
}

func (q *queue) post(fn func()) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.fns = append(q.fns, fn)
	q.mu.Unlock()
	q.wake.Signal()
}

// close ends the queue's goroutine once the work posted to it is done. Nothing may be posted
// after it.
func (q *queue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.wake.Signal()
}

// drain waits up to d for work already queued on q to finish.
func (q *queue) drain(d time.Duration) {
	done := make(chan struct{})
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.fns = append(q.fns, func() { close(done) })
	q.mu.Unlock()
	q.wake.Signal()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

func (q *queue) do(fn func()) {
	done := make(chan *panicked, 1)
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.fns = append(q.fns, func() {
		ok := false
		defer func() {
			if ok {
				done <- nil
				return
			}
			done <- &panicked{value: recover(), stack: debug.Stack()}
		}()
		fn()
		ok = true
	})
	q.mu.Unlock()
	q.wake.Signal()
	if p := <-done; p != nil {
		panic(p)
	}
}

type panicked struct {
	value any
	stack []byte
}

func (p *panicked) String() string { return fmt.Sprint(p.value) }

func catch(err *error) {
	r := recover()
	if r == nil {
		return
	}
	stack := debug.Stack()
	if p, ok := r.(*panicked); ok {
		r, stack = p.value, p.stack
	}
	log.Printf("mobile: %v\n%s", r, stack)
	if err != nil {
		*err = errors.New(locales.AppErrorInternal(fmt.Sprint(r)))
	}
}
