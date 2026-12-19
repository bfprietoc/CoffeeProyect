package service

import (
	"coffeeproyect/internal/domain"
	"testing"
)

const feePct = 3.1535
const feeFixed = 83300 // $833 = 700 + IVA 19%, en centavos

// TestCheckout_wompiChannelAddsGatewayFee: el canal wompi gross-up el subtotal
// con el recargo de pasarela; el manual no paga recargo.
func TestCheckout_wompiChannelAddsGatewayFee(t *testing.T) {
	svc, cartStore, userStore := newCheckoutSvc()
	svc = svc.WithGatewayFee(feePct, feeFixed)
	userID := resolveUserID(userStore)
	addressID := resolveFirstAddress(userStore, userID)
	// el store de memoria siembra el catálogo: availCoffeeID cuesta 8.500.000
	subtotal := 8500000

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: subtotal,
	})

	order, err := svc.PlaceOrder(userID, addressID, domain.PaymentChannelWompi, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if order.GatewayFeeCents <= 0 {
		t.Fatalf("expected gateway fee > 0, got %d", order.GatewayFeeCents)
	}
	if order.TotalCents != subtotal+order.GatewayFeeCents {
		t.Errorf("total %d != subtotal+fee %d", order.TotalCents, subtotal+order.GatewayFeeCents)
	}
	// punto de equilibrio: neto tras comisión ≈ subtotal (±2 por redondeo)
	gross := float64(order.TotalCents)
	net := gross - (gross*feePct/100 + float64(feeFixed))
	if diff := net - float64(subtotal); diff < -2 || diff > 2 {
		t.Errorf("neto %f se sale de ±2 del subtotal %d", net, subtotal)
	}
	// ancla contra la fórmula REAL de Wompi (2,65% + $700 + IVA 19% sobre la
	// comisión): evita que un fijo en unidades equivocadas (p. ej. 833 en vez
	// de 83.300 centavos) pase desapercibido porque el gross-up es autosistente.
	realCommission := gross*0.0265*1.19 + 70000*1.19
	realNet := gross - realCommission
	if diff := realNet - float64(subtotal); diff < -2 || diff > 2 {
		t.Errorf("neto con fórmula real de Wompi %f se sale de ±2 del subtotal %d", realNet, subtotal)
	}
}

func TestCheckout_manualChannelNoFee(t *testing.T) {
	svc, cartStore, userStore := newCheckoutSvc()
	svc = svc.WithGatewayFee(feePct, feeFixed)
	userID := resolveUserID(userStore)
	addressID := resolveFirstAddress(userStore, userID)
	subtotal := 8500000

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: subtotal,
	})

	order, err := svc.PlaceOrder(userID, addressID, domain.PaymentChannelManual, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if order.GatewayFeeCents != 0 {
		t.Errorf("canal manual no debe tener recargo, got %d", order.GatewayFeeCents)
	}
	if order.TotalCents != subtotal {
		t.Errorf("total %d != subtotal %d", order.TotalCents, subtotal)
	}
}

// TestCheckout_validationEstimatesWompiFee: la estimación del checkout y el
// recargo final de la orden wompi usan el mismo cálculo.
func TestCheckout_validationEstimatesWompiFee(t *testing.T) {
	svc, cartStore, userStore := newCheckoutSvc()
	svc = svc.WithGatewayFee(feePct, feeFixed)
	userID := resolveUserID(userStore)
	addressID := resolveFirstAddress(userStore, userID)

	cartStore.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 2, UnitPriceCents: 8500000,
	})

	val, err := svc.Validate(userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val.GatewayFeeCents <= 0 {
		t.Fatalf("expected validation fee estimate > 0, got %d", val.GatewayFeeCents)
	}

	order, err := svc.PlaceOrder(userID, addressID, domain.PaymentChannelWompi, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if order.GatewayFeeCents != val.GatewayFeeCents {
		t.Errorf("fee orden %d != estimación validación %d", order.GatewayFeeCents, val.GatewayFeeCents)
	}
}