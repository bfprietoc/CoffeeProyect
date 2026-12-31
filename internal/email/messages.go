package email

import (
	"fmt"
	"log"
	"net/url"

	"coffeeproyect/internal/domain"
)

// ShortID acorta el UUID del pedido como lo muestra el panel.
func ShortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// supportLink arma el link wa.me con el id del pedido pre-llenado. Número
// vacío (sin WHATSAPP_NUMBER) → link vacío y las plantillas ocultan el botón.
func supportLink(waNumber, orderID string) string {
	if waNumber == "" {
		return ""
	}
	text := fmt.Sprintf("Hola Beardtisan 👋 Tengo una consulta sobre mi pedido %s.", ShortID(orderID))
	return "https://wa.me/" + waNumber + "?text=" + url.QueryEscape(text)
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func baseData(o domain.Order, waNumber string) Data {
	d := Data{
		CustomerName: derefStr(o.CustomerName),
		OrderID:      ShortID(o.ID),
		Subtotal:     FormatCOP(o.TotalCents - o.GatewayFeeCents),
		Total:        FormatCOP(o.TotalCents),
		SupportURL:   supportLink(waNumber, o.ID),
	}
	if o.GatewayFeeCents > 0 {
		d.Fee = FormatCOP(o.GatewayFeeCents)
	}
	if o.GrindNote != nil {
		d.GrindNote = *o.GrindNote
	}
	for _, it := range o.Items {
		d.Items = append(d.Items, Item{
			Name: it.CoffeeName,
			Qty:  it.Quantity,
			Line: FormatCOP(it.SubtotalCents),
		})
	}
	return d
}

// Created arma el correo de pedido recibido (pendiente de pago). En canal
// wompi incluye el link a la página de la orden, donde está el botón de pago.
func Created(o domain.Order, siteURL, waNumber string) (Message, error) {
	d := baseData(o, waNumber)
	d.Channel = string(o.PaymentChannel)
	if d.Channel == "wompi" && siteURL != "" {
		d.PaymentURL = siteURL + "/orders/" + o.ID
	}
	return build("order_created", o, d)
}

// Paid arma el comprobante de pago recibido.
func Paid(o domain.Order, waNumber string) (Message, error) {
	return build("order_paid", o, baseData(o, waNumber))
}

// Delivered arma el correo de cierre cuando el pedido llega a entregado.
func Delivered(o domain.Order, waNumber string) (Message, error) {
	d := baseData(o, waNumber)
	if o.TrackingNumber != nil && *o.TrackingNumber != "" {
		d.Extra = "Guía: " + *o.TrackingNumber
	}
	return build("order_delivered", o, d)
}

func build(name string, o domain.Order, d Data) (Message, error) {
	to := derefStr(o.CustomerEmail)
	if to == "" {
		log.Printf("email %s: orden %s sin customer_email — se omite", name, ShortID(o.ID))
		return Message{}, fmt.Errorf("orden sin correo del comprador")
	}
	html, text, err := Render(name, d)
	if err != nil {
		return Message{}, fmt.Errorf("render %s: %w", name, err)
	}
	return Message{
		To:      to,
		Subject: subjectFor(name, d.OrderID),
		HTML:    html,
		Text:    text,
	}, nil
}

func subjectFor(name, shortID string) string {
	switch name {
	case "order_created":
		return fmt.Sprintf("Recibimos tu pedido #%s — Beardtisan", shortID)
	case "order_paid":
		return fmt.Sprintf("Pago recibido — pedido #%s", shortID)
	default:
		return fmt.Sprintf("Tu pedido #%s fue entregado — Beardtisan", shortID)
	}
}