package service

import (
	"coffeeproyect/internal/domain"
	"testing"
)

// TestCheckout_snapshotsCustomer: la orden guarda un snapshot del comprador
// (nombre y correo) al momento de la compra — migración 015. El panel lo
// usa para saber quién pidió qué aunque el usuario cambie de correo.
func TestCheckout_snapshotsCustomer(t *testing.T) {
	svc, cartStore, userStore, _ := newCheckoutSvcWithCoffee()
	userID := resolveUserID(userStore)
	addressID := resolveFirstAddress(userStore, userID)

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: 8500000,
	})

	order, err := svc.PlaceOrder(userID, addressID, domain.PaymentChannelManual, "")
	if err != nil {
		t.Fatalf("place order: %v", err)
	}
	if order.CustomerName == nil || *order.CustomerName != "Test" {
		t.Fatalf("customer_name snapshot: got %v, want \"Test\"", order.CustomerName)
	}
	if order.CustomerEmail == nil || *order.CustomerEmail != "t@test.com" {
		t.Fatalf("customer_email snapshot: got %v, want \"t@test.com\"", order.CustomerEmail)
	}
}