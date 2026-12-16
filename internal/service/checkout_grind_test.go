package service

import (
	"coffeeproyect/internal/domain"
	"errors"
	"strings"
	"testing"
)

// TestCheckout_grindNoteStored: la nota de molienda se sanitiza (saltos de
// línea y espacios colapsados) y llega a la orden.
func TestCheckout_grindNoteStored(t *testing.T) {
	svc, cartStore, userStore := newCheckoutSvc()
	userID := resolveUserID(userStore)
	addressID := resolveFirstAddress(userStore, userID)

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: 8500000,
	})

	order, err := svc.PlaceOrder(userID, addressID, domain.PaymentChannelManual,
		"  Molido (gruesa)\n —  prensa francesa  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if order.GrindNote == nil {
		t.Fatal("expected grind note to be stored")
	}
	if want := "Molido (gruesa) — prensa francesa"; *order.GrindNote != want {
		t.Fatalf("grind note = %q, want %q", *order.GrindNote, want)
	}
}

// TestCheckout_grindNoteEmpty: sin nota, la orden queda con NULL.
func TestCheckout_grindNoteEmpty(t *testing.T) {
	svc, cartStore, userStore := newCheckoutSvc()
	userID := resolveUserID(userStore)
	addressID := resolveFirstAddress(userStore, userID)

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: 8500000,
	})

	order, err := svc.PlaceOrder(userID, addressID, domain.PaymentChannelManual, "   \n  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if order.GrindNote != nil {
		t.Fatalf("expected nil grind note for blank input, got %q", *order.GrindNote)
	}
}

// TestCheckout_grindNoteTooLong: más de 200 runas se rechaza.
func TestCheckout_grindNoteTooLong(t *testing.T) {
	svc, cartStore, userStore := newCheckoutSvc()
	userID := resolveUserID(userStore)
	addressID := resolveFirstAddress(userStore, userID)

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: 8500000,
	})

	_, err := svc.PlaceOrder(userID, addressID, domain.PaymentChannelManual,
		strings.Repeat("a", 201))
	if !errors.Is(err, domain.ErrGrindNoteTooLong) {
		t.Fatalf("expected ErrGrindNoteTooLong, got %v", err)
	}
}