package service

import (
	"context"
	"log"
	"time"

	"coffeeproyect/internal/store"
)

// OrderSweeper cancels stale unpaid orders and restores their stock.
// An order is stale when it is still in `confirmed` status, still pending
// payment, and older than the TTL. Orders in later statuses are never
// touched (the admin may be preparing them).
type OrderSweeper struct {
	store    store.OrderStore
	service  *OrderService
	ttl      time.Duration
	interval time.Duration
	now      func() time.Time
}

func NewOrderSweeper(orders store.OrderStore, orderSvc *OrderService, ttl, interval time.Duration) *OrderSweeper {
	return &OrderSweeper{
		store:    orders,
		service:  orderSvc,
		ttl:      ttl,
		interval: interval,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// SweepOnce cancels every stale order. Returns the number cancelled.
// Individual failures are logged and skipped — the sweep continues.
func (s *OrderSweeper) SweepOnce() (int, error) {
	cutoff := s.now().Add(-s.ttl)
	orders, err := s.store.ListUnpaidOlderThan(cutoff)
	if err != nil {
		return 0, err
	}

	cancelled := 0
	for _, o := range orders {
		if _, err := s.service.CancelAdmin(o.ID); err != nil {
			log.Printf("sweeper: cancel order %s: %v", o.ID, err)
			continue
		}
		cancelled++
		log.Printf("sweeper: cancelled stale order %s (created %s, status %s)", o.ID, o.CreatedAt.Format(time.RFC3339), o.Status)
	}
	return cancelled, nil
}

// Run sweeps periodically until ctx is cancelled. It never panics and never
// blocks the caller — call it in a goroutine.
func (s *OrderSweeper) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.SweepOnce(); err != nil {
				log.Printf("sweeper: sweep failed: %v", err)
			}
		}
	}
}
