package domain

import (
	"math"
	"time"
)

type OrderStatus string

const (
	OrderStatusConfirmed  OrderStatus = "confirmed"
	OrderStatusProcessing OrderStatus = "processing"
	OrderStatusShipped    OrderStatus = "shipped"
	OrderStatusDelivered  OrderStatus = "delivered"
	OrderStatusCancelled  OrderStatus = "cancelled"
)

type PaymentStatus string

const (
	PaymentStatusPending PaymentStatus = "pending"
	PaymentStatusPaid    PaymentStatus = "paid"
	PaymentStatusFailed  PaymentStatus = "failed"
)

// PaymentChannel differentiates how an order is expected to be paid
// (PRODUCTION_PLAN Fase 5): online via Wompi, or coordinated manually
// with the roaster over WhatsApp (admin marks it paid). The sweeper uses
// a longer TTL for the manual channel.
type PaymentChannel string

const (
	PaymentChannelWompi   PaymentChannel = "wompi"
	PaymentChannelManual  PaymentChannel = "manual_whatsapp"
	PaymentChannelDefault PaymentChannel = PaymentChannelManual
)

// ValidPaymentChannel reports whether ch is one of the known channels.
func ValidPaymentChannel(ch PaymentChannel) bool {
	return ch == PaymentChannelWompi || ch == PaymentChannelManual
}

// IsTerminal reports whether the payment reached a final outcome.
func (s PaymentStatus) IsTerminal() bool {
	return s == PaymentStatusPaid || s == PaymentStatusFailed
}

// IsRetryable reports whether the payment may be attempted again.
func (s PaymentStatus) IsRetryable() bool {
	return s == PaymentStatusPending || s == PaymentStatusFailed
}

func (s OrderStatus) IsCancellable() bool {
	switch s {
	case OrderStatusConfirmed, OrderStatusProcessing:
		return true
	}
	return false
}

type Order struct {
	ID                   string         `json:"id"`
	UserID               string         `json:"user_id"`
	Items                []OrderItem    `json:"items"`
	ShippingStreet       string         `json:"shipping_street"`
	ShippingCity         string         `json:"shipping_city"`
	ShippingDept         string         `json:"shipping_department"`
	ShippingCountry      string         `json:"shipping_country"`
	TotalCents           int            `json:"total_cents"`
	// GatewayFeeCents es el recargo de pasarela incluido en TotalCents cuando
	// la orden se paga por wompi (0 en canal manual e histórico). See GatewayFee.
	GatewayFeeCents      int            `json:"gateway_fee_cents"`
	// GrindNote es la nota de molienda que el cliente dejó en el checkout
	// (texto compuesto, p. ej. "Molido (gruesa) — prensa francesa"). NULL en
	// órdenes históricas o cuando el cliente no la dejó.
	GrindNote            *string        `json:"grind_note,omitempty"`
	// Snapshot del comprador al momento de la orden (registro histórico:
	// el usuario puede cambiar de correo o dejar de existir). NULL en
	// órdenes anteriores a la migración 015.
	CustomerName         *string        `json:"customer_name,omitempty"`
	CustomerEmail        *string        `json:"customer_email,omitempty"`
	Currency             string         `json:"currency"`
	Status               OrderStatus    `json:"status"`
	TrackingNumber       *string        `json:"tracking_number,omitempty"`
	PaymentStatus        PaymentStatus  `json:"payment_status"`
	PaymentChannel       PaymentChannel `json:"payment_channel"`
	PaymentProvider      *string        `json:"payment_provider,omitempty"`
	PaymentReference     *string        `json:"payment_reference,omitempty"`
	PaymentTransactionID *string        `json:"payment_transaction_id,omitempty"`
	PaidAt               *time.Time     `json:"paid_at,omitempty"`
	CreatedAt            time.Time      `json:"created_at"`
	UpdatedAt            time.Time      `json:"updated_at"`
}

type OrderItem struct {
	ID             string `json:"id"`
	CoffeeID       string `json:"coffee_id"`
	CoffeeName     string `json:"coffee_name"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents int    `json:"unit_price_cents"`
	SubtotalCents  int    `json:"subtotal_cents"`
}

// GatewayFee calcula el recargo de pasarela para que el comercio netee el
// subtotal cuando el cliente paga por wompi. Wompi cobra su comisión (plan
// Avanzado: 2,65% + $700 + IVA sobre la comisión ≈ 3,1535% + $833,
// es decir 83.300 centavos de fijo) sobre el
// MONTO TOTAL cobrado, incluido el propio recargo; por eso el gross-up es:
//
//	gross = ceil((subtotal + fixed) / (1 - pct/100));  fee = gross - subtotal
//
// `pct` va en porcentaje (3.1535), `fixed` y `subtotal` en centavos COP.
// Con pct=0 el recargo es 0 (canal manual / config apagada).
func GatewayFee(subtotalCents int, pct float64, fixedCents int) int {
	if subtotalCents <= 0 || pct <= 0 || pct >= 100 {
		return 0
	}
	denominator := 1 - pct/100
	gross := int(math.Ceil(float64(subtotalCents+fixedCents) / denominator))
	fee := gross - subtotalCents
	if fee < 0 {
		return 0
	}
	return fee
}

// PaymentPatch carries optional updates for an order's payment lifecycle.
// Nil pointers / false flags mean "keep current value".
type PaymentPatch struct {
	Reference     *string
	TransactionID *string
	Provider      *string
	Status        PaymentStatus
	SetStatus     bool
	PaidAt        *time.Time
	SetPaidAt     bool // explicit clear via PaidAt=nil
}
