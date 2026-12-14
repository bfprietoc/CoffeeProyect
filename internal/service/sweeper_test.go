package service

import (
	"coffeeproyect/internal/domain"
	memstore "coffeeproyect/internal/store/memory"
	"testing"
	"time"
)

func seedConfirmedOrder(t *testing.T, orderStore *memstore.OrderStore) domain.Order {
	t.Helper()
	o, err := orderStore.Create(domain.Order{
		UserID:     "u1",
		Status:     domain.OrderStatusConfirmed,
		TotalCents: 1000, Currency: "COP",
		ShippingStreet: "St", ShippingCity: "City", ShippingDept: "Dept", ShippingCountry: "CO",
		Items: []domain.OrderItem{{CoffeeID: availCoffeeID, CoffeeName: "Café", Quantity: 1, UnitPriceCents: 1000}},
	})
	if err != nil {
		t.Fatalf("seed order: %v", err)
	}
	return o
}

func TestSweepOnce_cancelsStaleConfirmedOrder(t *testing.T) {
	orderStore := memstore.NewOrderStore()
	orderSvc := NewOrderService(orderStore)
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 2*time.Hour, 5*time.Minute)
	// pretend "now" is 3 hours after creation → the order is stale
	sweeper.now = func() time.Time { return time.Now().UTC().Add(3 * time.Hour) }

	seedConfirmedOrder(t, orderStore)

	n, err := sweeper.SweepOnce()
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n != 1 {
		t.Errorf("expected 1 cancelled order, got %d", n)
	}
	orders, _ := orderStore.ListAll("", 50, 0)
	if orders[0].Status != domain.OrderStatusCancelled {
		t.Errorf("expected cancelled, got %s", orders[0].Status)
	}
}

func TestSweepOnce_leavesFreshOrdersAlone(t *testing.T) {
	orderStore := memstore.NewOrderStore()
	orderSvc := NewOrderService(orderStore)
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 2*time.Hour, 5*time.Minute)

	seedConfirmedOrder(t, orderStore)
	n, err := sweeper.SweepOnce()
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n != 0 {
		t.Errorf("expected 0 cancelled orders, got %d", n)
	}
}

func TestSweepOnce_leavesPaidOrdersAlone(t *testing.T) {
	orderStore := memstore.NewOrderStore()
	orderSvc := NewOrderService(orderStore)
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 2*time.Hour, 5*time.Minute)
	sweeper.now = func() time.Time { return time.Now().UTC().Add(3 * time.Hour) }

	o := seedConfirmedOrder(t, orderStore)
	if _, err := orderSvc.MarkPaid(o.ID); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	n, err := sweeper.SweepOnce()
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n != 0 {
		t.Errorf("expected 0 cancelled orders, got %d", n)
	}
}

func TestSweepOnce_leavesProcessingOrdersAlone(t *testing.T) {
	orderStore := memstore.NewOrderStore()
	orderSvc := NewOrderService(orderStore)
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 2*time.Hour, 5*time.Minute)
	sweeper.now = func() time.Time { return time.Now().UTC().Add(3 * time.Hour) }

	o := seedConfirmedOrder(t, orderStore)
	if _, err := orderSvc.MarkPaid(o.ID); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	if _, err := orderSvc.UpdateStatus(o.ID, domain.OrderStatusProcessing, nil); err != nil {
		t.Fatalf("processing: %v", err)
	}
	n, err := sweeper.SweepOnce()
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n != 0 {
		t.Errorf("expected 0 cancelled orders, got %d", n)
	}
}

func TestSweepOnce_manualChannelGetsLongerTTL(t *testing.T) {
	orderStore := memstore.NewOrderStore()
	orderSvc := NewOrderService(orderStore)
	// wompi 2 h, manual 24 h
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 24*time.Hour, 5*time.Minute)
	sweeper.now = func() time.Time { return time.Now().UTC().Add(3 * time.Hour) }

	o, err := orderStore.Create(domain.Order{
		UserID:         "u1",
		Status:         domain.OrderStatusConfirmed,
		PaymentChannel: domain.PaymentChannelManual,
		TotalCents:     1000, Currency: "COP",
		ShippingStreet: "St", ShippingCity: "City", ShippingDept: "Dept", ShippingCountry: "CO",
		Items: []domain.OrderItem{{CoffeeID: availCoffeeID, CoffeeName: "Café", Quantity: 1, UnitPriceCents: 1000}},
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	n, err := sweeper.SweepOnce()
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n != 0 {
		t.Errorf("manual order at 3h must survive (24h TTL), got %d cancelled", n)
	}
	got, _ := orderStore.GetByID(o.ID)
	if got.Status != domain.OrderStatusConfirmed {
		t.Errorf("expected confirmed, got %s", got.Status)
	}

	// 25 h later → stale for the manual channel
	sweeper.now = func() time.Time { return time.Now().UTC().Add(25 * time.Hour) }
	n, err = sweeper.SweepOnce()
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n != 1 {
		t.Errorf("expected 1 cancelled manual order at 25h, got %d", n)
	}
}

func TestSweepOnce_wompiChannelCancelledAtShortTTL(t *testing.T) {
	orderStore := memstore.NewOrderStore()
	orderSvc := NewOrderService(orderStore)
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 24*time.Hour, 5*time.Minute)
	sweeper.now = func() time.Time { return time.Now().UTC().Add(3 * time.Hour) }

	_, err := orderStore.Create(domain.Order{
		UserID:         "u1",
		Status:         domain.OrderStatusConfirmed,
		PaymentChannel: domain.PaymentChannelWompi,
		TotalCents:     1000, Currency: "COP",
		ShippingStreet: "St", ShippingCity: "City", ShippingDept: "Dept", ShippingCountry: "CO",
		Items: []domain.OrderItem{{CoffeeID: availCoffeeID, CoffeeName: "Café", Quantity: 1, UnitPriceCents: 1000}},
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	n, err := sweeper.SweepOnce()
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n != 1 {
		t.Errorf("expected 1 cancelled wompi order at 3h (2h TTL), got %d", n)
	}
}
