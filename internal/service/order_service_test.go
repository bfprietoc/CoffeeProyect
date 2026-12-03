package service

import (
	"coffeeproyect/internal/domain"
	memstore "coffeeproyect/internal/store/memory"
	"errors"
	"testing"
	"time"
)

func setupOrderService() (*OrderService, *memstore.OrderStore, string) {
	orderStore := memstore.NewOrderStore()
	svc := NewOrderService(orderStore)

	// pre-seed an order
	order := domain.Order{
		UserID:          testUserID,
		Status:          domain.OrderStatusConfirmed,
		TotalCents:      8500000,
		Currency:        "COP",
		ShippingStreet:  "Calle 1",
		ShippingCity:    "Bogotá",
		ShippingDept:    "Cundi",
		ShippingCountry: "CO",
		Items: []domain.OrderItem{
			{CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92", Quantity: 1, UnitPriceCents: 8500000},
		},
	}
	created, _ := orderStore.Create(order)
	return svc, orderStore, created.ID
}

func TestOrderService_GetByID_success(t *testing.T) {
	svc, _, orderID := setupOrderService()

	o, err := svc.GetByID(orderID, testUserID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.ID != orderID {
		t.Errorf("got wrong order ID: %s", o.ID)
	}
}

func TestOrderService_GetByID_wrongUser(t *testing.T) {
	svc, _, orderID := setupOrderService()

	_, err := svc.GetByID(orderID, "other-user")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestOrderService_ListByUser(t *testing.T) {
	svc, _, _ := setupOrderService()

	orders, err := svc.ListByUser(testUserID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(orders) != 1 {
		t.Errorf("expected 1 order, got %d", len(orders))
	}
}

func TestOrderService_Cancel_success(t *testing.T) {
	svc, _, orderID := setupOrderService()

	o, err := svc.Cancel(orderID, testUserID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.Status != domain.OrderStatusCancelled {
		t.Errorf("expected cancelled, got %s", o.Status)
	}
}

func TestOrderService_Cancel_wrongUser(t *testing.T) {
	svc, _, orderID := setupOrderService()

	_, err := svc.Cancel(orderID, "other-user")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestOrderService_Cancel_notCancellable(t *testing.T) {
	svc, orderStore, orderID := setupOrderService()

	// deliver the order first
	orderStore.UpdateStatus(orderID, domain.OrderStatusDelivered, nil)

	_, err := svc.Cancel(orderID, testUserID)
	if !errors.Is(err, domain.ErrOrderNotCancellable) {
		t.Errorf("expected ErrOrderNotCancellable, got %v", err)
	}
}

func TestOrderService_UpdateStatus_processingRequiresPayment(t *testing.T) {
	svc, orderStore, orderID := setupOrderService()

	t.Run("unpaid order rejected", func(t *testing.T) {
		_, err := svc.UpdateStatus(orderID, domain.OrderStatusProcessing, nil)
		if !errors.Is(err, domain.ErrPaymentRequired) {
			t.Errorf("expected ErrPaymentRequired, got %v", err)
		}
	})

	t.Run("paid order accepted", func(t *testing.T) {
		paidAt := time.Now().UTC()
		_, err := orderStore.UpdatePayment(orderID, domain.PaymentPatch{
			SetStatus: true, Status: domain.PaymentStatusPaid, SetPaidAt: true, PaidAt: &paidAt,
		})
		if err != nil {
			t.Fatalf("mark paid: %v", err)
		}
		o, err := svc.UpdateStatus(orderID, domain.OrderStatusProcessing, nil)
		if err != nil {
			t.Fatalf("paid order must advance: %v", err)
		}
		if o.Status != domain.OrderStatusProcessing {
			t.Errorf("expected processing, got %s", o.Status)
		}
	})

	t.Run("non-processing transitions skip the guard", func(t *testing.T) {
		// fresh order (unpaid): shipping/cancel behave as before
		_, err := svc.UpdateStatus(orderID, domain.OrderStatusShipped, nil)
		// shipped is allowed even though the order was paid (not required by rule)
		if err != nil {
			t.Errorf("non-processing transition rejected: %v", err)
		}
	})
}

func TestOrderService_MarkPaid_success(t *testing.T) {
	svc, _, orderID := setupOrderService()

	o, err := svc.MarkPaid(orderID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.PaymentStatus != domain.PaymentStatusPaid {
		t.Errorf("expected paid, got %s", o.PaymentStatus)
	}
	if o.PaidAt == nil {
		t.Error("expected PaidAt set")
	}
	if o.PaymentProvider == nil || *o.PaymentProvider != "manual" {
		t.Errorf("expected provider=manual, got %v", o.PaymentProvider)
	}
	if o.Status != domain.OrderStatusConfirmed {
		t.Errorf("MarkPaid must not change status, got %s", o.Status)
	}
}

func TestOrderService_MarkPaid_alreadyPaid(t *testing.T) {
	svc, _, orderID := setupOrderService()

	if _, err := svc.MarkPaid(orderID); err != nil {
		t.Fatalf("first mark paid: %v", err)
	}
	_, err := svc.MarkPaid(orderID)
	if !errors.Is(err, domain.ErrPaymentAlreadyPaid) {
		t.Errorf("expected ErrPaymentAlreadyPaid, got %v", err)
	}
}

func TestOrderService_MarkPaid_cancelled(t *testing.T) {
	svc, orderStore, orderID := setupOrderService()
	if _, err := svc.MarkPaid(orderID); err != nil {
		t.Fatalf("first mark paid: %v", err)
	}
	// cancel the order after it's paid
	if _, err := orderStore.Cancel(orderID, testUserID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	_, err := svc.MarkPaid(orderID)
	if !errors.Is(err, domain.ErrPaymentUnavailable) {
		t.Errorf("expected ErrPaymentUnavailable, got %v", err)
	}
}

func TestOrderService_MarkPaid_notFound(t *testing.T) {
	svc, _, _ := setupOrderService()
	_, err := svc.MarkPaid("does-not-exist")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestOrderService_CancelAdmin_success(t *testing.T) {
	svc, _, orderID := setupOrderService()

	o, err := svc.CancelAdmin(orderID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.Status != domain.OrderStatusCancelled {
		t.Errorf("expected cancelled, got %s", o.Status)
	}
}

func TestOrderService_CancelAdmin_notCancellable(t *testing.T) {
	svc, orderStore, orderID := setupOrderService()
	if _, err := orderStore.UpdateStatus(orderID, domain.OrderStatusDelivered, nil); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	_, err := svc.CancelAdmin(orderID)
	if !errors.Is(err, domain.ErrOrderNotCancellable) {
		t.Errorf("expected ErrOrderNotCancellable, got %v", err)
	}
}
