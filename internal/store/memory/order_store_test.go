package memory

import (
	"coffeeproyect/internal/domain"
	"testing"
	"time"
)

func seededOrder(id string, createdAt time.Time, status domain.OrderStatus, paymentStatus domain.PaymentStatus) domain.Order {
	return domain.Order{
		ID:              id,
		UserID:          "u1",
		Status:          status,
		PaymentStatus:   paymentStatus,
		TotalCents:      1000,
		Currency:        "COP",
		CreatedAt:       createdAt,
		UpdatedAt:       createdAt,
		ShippingStreet:  "Calle 1",
		ShippingCity:    "Bogotá",
		ShippingDept:    "Cundi",
		ShippingCountry: "CO",
		Items:           []domain.OrderItem{{ID: "i1", CoffeeID: "c1", CoffeeName: "Café", Quantity: 1, UnitPriceCents: 1000}},
	}
}

func TestMemoryOrderStore_CancelAnyone_success(t *testing.T) {
	s := NewOrderStore()
	o, _ := s.Create(domain.Order{
		UserID:     "someone-else",
		Status:     domain.OrderStatusConfirmed,
		TotalCents: 1000, Currency: "COP",
		Items: []domain.OrderItem{{CoffeeID: "c1", CoffeeName: "Café", Quantity: 1, UnitPriceCents: 1000}},
	})
	c, err := s.CancelAnyone(o.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Status != domain.OrderStatusCancelled {
		t.Errorf("expected cancelled, got %s", c.Status)
	}
}

func TestMemoryOrderStore_CancelAnyone_notFound(t *testing.T) {
	s := NewOrderStore()
	_, err := s.CancelAnyone("does-not-exist")
	if err != domain.ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestMemoryOrderStore_CancelAnyone_notCancellable(t *testing.T) {
	s := NewOrderStore()
	o, _ := s.Create(domain.Order{
		UserID:     "someone-else",
		Status:     domain.OrderStatusConfirmed,
		TotalCents: 1000, Currency: "COP",
		Items: []domain.OrderItem{{CoffeeID: "c1", CoffeeName: "Café", Quantity: 1, UnitPriceCents: 1000}},
	})
	s.UpdateStatus(o.ID, domain.OrderStatusDelivered, nil)
	_, err := s.CancelAnyone(o.ID)
	if err != domain.ErrOrderNotCancellable {
		t.Errorf("expected ErrOrderNotCancellable, got %v", err)
	}
}

func TestMemoryOrderStore_ListUnpaidOlderThan(t *testing.T) {
	s := NewOrderStore()
	old := time.Now().UTC().Add(-3 * time.Hour)
	fresh := time.Now().UTC().Add(-30 * time.Minute)

	// old + confirmed + pending → match
	s.orders["old-pending"] = seededOrder("old-pending", old, domain.OrderStatusConfirmed, domain.PaymentStatusPending)
	// old + paid → no match
	s.orders["old-paid"] = seededOrder("old-paid", old, domain.OrderStatusConfirmed, domain.PaymentStatusPaid)
	// old + processing → no match (only confirmed)
	s.orders["old-processing"] = seededOrder("old-processing", old, domain.OrderStatusProcessing, domain.PaymentStatusPending)
	// fresh + pending → no match (too recent)
	s.orders["fresh-pending"] = seededOrder("fresh-pending", fresh, domain.OrderStatusConfirmed, domain.PaymentStatusPending)
	// fresh + paid + processing → no match
	s.orders["fresh-delivered"] = seededOrder("fresh-delivered", fresh, domain.OrderStatusDelivered, domain.PaymentStatusPaid)

	cutoff := time.Now().UTC().Add(-2 * time.Hour)
	got, err := s.ListUnpaidOlderThan(cutoff)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].ID != "old-pending" {
		ids := make([]string, 0, len(got))
		for _, o := range got {
			ids = append(ids, o.ID)
		}
		t.Errorf("expected only old-pending, got %v", ids)
	}
}
