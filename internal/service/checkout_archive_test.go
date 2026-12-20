package service

import (
	"coffeeproyect/internal/domain"
	memstore "coffeeproyect/internal/store/memory"
	"testing"
)

// newCheckoutSvcWithCoffee como newCheckoutSvc pero devuelve el coffee store
// para poder archivar cafés en los tests.
func newCheckoutSvcWithCoffee() (*CheckoutService, *memstore.CartStore, *memstore.UserStore, *memstore.CoffeeStore) {
	coffeeStore := memstore.NewCoffeeStore()
	cartStore := memstore.NewCartStore()
	orderStore := memstore.NewOrderStore()
	userStore := memstore.NewUserStore()

	u, _ := userStore.Create(domain.User{
		Name: "Test", Email: "t@test.com", PasswordHash: "x",
	})
	_, _ = userStore.AddAddress(domain.Address{
		UserID: u.ID, Label: "casa", Street: "Calle 1",
		City: "Bogotá", Department: "Cundi", Country: "CO",
	})

	svc := NewCheckoutService(cartStore, coffeeStore, orderStore, userStore)
	return svc, cartStore, userStore, coffeeStore
}

// TestCheckout_archivedCoffeeRejected: un café archivado no puede pedirse —
// el checkout lo rechaza aunque el carrito lo tenga (el frente lo oculta, el
// carrito viejo puede quedar rezagado).
func TestCheckout_archivedCoffeeRejected(t *testing.T) {
	svc, cartStore, userStore, coffeeStore := newCheckoutSvcWithCoffee()
	userID := resolveUserID(userStore)
	addressID := resolveFirstAddress(userStore, userID)

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: 8500000,
	})

	if _, err := coffeeStore.SetArchived(availCoffeeID, true); err != nil {
		t.Fatalf("set archived: %v", err)
	}

	_, err := svc.PlaceOrder(userID, addressID, domain.PaymentChannelManual, "")
	if err != domain.ErrCoffeeArchived {
		t.Fatalf("expected ErrCoffeeArchived, got %v", err)
	}
}

// TestCheckout_archivedCoffeeValidateMarksUnavailable: la validación del
// checkout marca el ítem archivado como no disponible (no suma al total).
func TestCheckout_archivedCoffeeValidateMarksUnavailable(t *testing.T) {
	svc, cartStore, userStore, coffeeStore := newCheckoutSvcWithCoffee()
	userID := resolveUserID(userStore)

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: 8500000,
	})
	if _, err := coffeeStore.SetArchived(availCoffeeID, true); err != nil {
		t.Fatalf("set archived: %v", err)
	}

	result, err := svc.Validate(userID)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if result.TotalCents != 0 {
		t.Errorf("expected total 0 with archived item, got %d", result.TotalCents)
	}
}
