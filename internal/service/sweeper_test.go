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
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 5*time.Minute)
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
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 5*time.Minute)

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
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 5*time.Minute)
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
	sweeper := NewOrderSweeper(orderStore, orderSvc, 2*time.Hour, 5*time.Minute)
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
