package utils

import (
	"context"
	"sync"
)

type WorkerPool struct {
	tasks   chan func()
	done    chan struct{}
	workers sync.WaitGroup
	mu      sync.RWMutex
	closed  bool
}

func NewWorkerPool(size, capacity int) *WorkerPool {
	pool := &WorkerPool{tasks: make(chan func(), capacity), done: make(chan struct{})}
	for range size {
		pool.workers.Add(1)
		go func() {
			defer pool.workers.Done()
			for task := range pool.tasks {
				task()
			}
		}()
	}
	return pool
}

func (p *WorkerPool) TrySubmit(task func()) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return false
	}
	select {
	case p.tasks <- task:
		return true
	default:
		return false
	}
}

func (p *WorkerPool) Drain(ctx context.Context) error {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.tasks)
		go func() {
			p.workers.Wait()
			close(p.done)
		}()
	}
	p.mu.Unlock()

	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
