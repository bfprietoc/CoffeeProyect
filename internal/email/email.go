// Package email genera y entrega los correos transaccionales de Beardtisan
// (ver EMAILS_PLAN.md en el repo web). La generación vive aquí (plantillas
// embebidas + html/template/text/template); la entrega queda detrás de la
// interfaz Sender para poder cambiar de proveedor con config o un adaptador
// nuevo sin tocar plantillas ni disparadores.
package email

import (
	"bytes"
	"embed"
	"fmt"
	ht "html/template"
	"strconv"
	"strings"
	tt "text/template"
)

//go:embed templates/*.tmpl
var tplFS embed.FS

// Message es un correo listo para entregar.
type Message struct {
	To      string
	Subject string
	HTML    string
	Text    string
}

// Sender entrega un Message. Implementaciones: resend (API HTTP), smtp
// (relay genérico / Mailpit en dev), log (verificación) y noop (off).
type Sender interface {
	Send(m Message) error
}

// Item es una línea del pedido en el correo.
type Item struct {
	Name string
	Qty  int
	Line string
}

// Data son los datos que consumen las plantillas. Los campos opcionales
// (Fee, GrindNote, PaymentURL, SupportURL, Extra) pueden venir vacíos.
type Data struct {
	CustomerName string
	OrderID      string
	Items        []Item
	Subtotal     string
	Fee          string
	Total        string
	GrindNote    string
	Channel      string // "wompi" | "manual"
	PaymentURL   string
	SupportURL   string
	Extra        string
}

// FormatCOP formatea centavos como precio colombiano: 3500000 → "$ 3.500.000".
func FormatCOP(cents int) string {
	s := strconv.Itoa(cents)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var out []byte
	for i, r := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, '.')
		}
		out = append(out, r)
	}
	if neg {
		return "-$" + string(out)
	}
	return "$ " + string(out)
}

// Render devuelve el HTML y el texto alternativo de una plantilla
// ("order_created", "order_paid", "order_delivered").
func Render(name string, d Data) (html, text string, err error) {
	htTpl, err := ht.New(name + ".html").ParseFS(tplFS, "templates/"+name+".html.tmpl")
	if err != nil {
		return "", "", fmt.Errorf("parse html %s: %w", name, err)
	}
	ttTpl, err := tt.New(name + ".txt").ParseFS(tplFS, "templates/"+name+".txt.tmpl")
	if err != nil {
		return "", "", fmt.Errorf("parse text %s: %w", name, err)
	}
	var hb, tb bytes.Buffer
	if err := htTpl.ExecuteTemplate(&hb, name+".html.tmpl", d); err != nil {
		return "", "", fmt.Errorf("exec html %s: %w", name, err)
	}
	if err := ttTpl.ExecuteTemplate(&tb, name+".txt.tmpl", d); err != nil {
		return "", "", fmt.Errorf("exec text %s: %w", name, err)
	}
	return hb.String(), tb.String(), nil
}