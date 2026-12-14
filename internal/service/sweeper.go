package service

import (
	"context"
	"log"
	"time"

	"coffeeproyect/internal/domain"
	"coffeeproyect/internal/store"
)

// OrderSweeper cancels stale unpaid orders and restores their stock.
// An order is stale when it is still in `confirmed` status, still pending
// payment, and older than the TTL of its payment channel: the Wompi channel
// uses the short hold (payment is expected immediately), while the manual
// WhatsApp channel gets a longer window (the customer coordinates payment
// with the roaster). Orders in later statuses are never touched (the admin
// may be preparing them).
type OrderSweeper struct {
	store     store.OrderStore
	service   *OrderService
	ttl       time.Duration // wompi channel
	manualTTL time.Duration // manual_whatsapp channel
	interval  time.Duration
	now       func() time.Time
}

func NewOrderSweeper(orders store.OrderStore, orderSvc *OrderService, ttl, manualTTL, interval time.Duration) *OrderSweeper {
	return &OrderSweeper{
		store:     orders,
		service:   orderSvc,
		ttl:       ttl,
		manualTTL: manualTTL,
		interval:  interval,
		now:       func() time.Time { return time.Now().UTC() },
	}
}

// SweepOnce cancels every stale order. Returns the number cancelled.
// Individual failures are logged and skipped — the sweep continues.
func (s *OrderSweeper) SweepOnce() (int, error) {
	// Fetch with the shortest TTL cutoff; per-channel ages are applied below
	// so a single store query serves both channels.
	minTTL := s.ttl
	if s.manualTTL > 0 && (minTTL == 0 || s.manualTTL < minTTL) {
		minTTL = s.manualTTL
	}
	if minTTL <= 0 {
		return 0, nil
	}
	cutoff := s.now().Add(-minTTL)
	orders, err := s.store.ListUnpaidOlderThan(cutoff)
	if err != nil {
		return 0, err
	}

	cancelled := 0
	for _, o := range orders {
		ttl := s.ttl
		if o.PaymentChannel == domain.PaymentChannelManual {
			ttl = s.manualTTL
		}
		if ttl <= 0 {
			continue // that channel's sweeper is disabled
		}
		if s.now().Sub(o.CreatedAt) <= ttl {
			continue // fresh for its channel
		}
		if _, err := s.service.CancelAdmin(o.ID); err != nil {
			log.Printf("sweeper: cancel order %s: %v", o.ID, err)
			continue
		}
		cancelled++
		log.Printf("sweeper: cancelled stale order %s (channel %s, created %s, status %s)", o.ID, o.PaymentChannel, o.CreatedAt.Format(time.RFC3339), o.Status)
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
