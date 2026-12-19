package domain

import "testing"

func TestGatewayFee(t *testing.T) {
	cases := []struct {
		name     string
		subtotal int
		pct      float64
		fixed    int
		want     int
	}{
		{"sin recargo (pct 0)", 100000, 0, 83300, 0},
		{"carrito vacío", 0, 3.1535, 83300, 0},
		{"pct inválido", 100000, 100, 83300, 0},
		{"lote Huila 55.000", 5500000, 3.1535, 83300, 265103},
		{"venta 100.000", 10000000, 3.1535, 83300, 411631},
		{"solo fija", 50000, 0, 83300, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := GatewayFee(c.subtotal, c.pct, c.fixed)
			if got != c.want {
				t.Errorf("GatewayFee(%d, %v, %d) = %d, want %d", c.subtotal, c.pct, c.fixed, got, c.want)
			}
		})
	}
}

// TestGatewayFee_NetEqualsSubtotal verifica la propiedad de punto de
// equilibrio: gross - comisión(gross) ≈ subtotal, para cualquier subtotal.
func TestGatewayFee_NetEqualsSubtotal(t *testing.T) {
	pct, fixed := 3.1535, 833
	for _, subtotal := range []int{1000, 25000, 55000, 100000, 44000000, 1234567} {
		gross := subtotal + GatewayFee(subtotal, pct, fixed)
		fee := float64(gross)*pct/100 + float64(fixed)
		net := float64(gross) - fee
		if diff := net - float64(subtotal); diff < -2 || diff > 2 {
			t.Errorf("subtotal %d: neto %f se sale de ±2", subtotal, net)
		}
	}
}