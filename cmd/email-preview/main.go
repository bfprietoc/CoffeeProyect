// Command email-preview renderiza las plantillas de correo con datos de
// ejemplo a /tmp/emails/ para revisarlas en navegador sin enviar nada
// (CHECKPOINT B del EMAILS_PLAN.md).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"coffeeproyect/internal/email"
)

func main() {
	out := "/tmp/emails"
	if err := os.MkdirAll(out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	support := "https://wa.me/573133398651?text=Hola%20Beardtisan%2C%20tengo%20una%20consulta%20sobre%20mi%20pedido%20a1b2c3d4."
	base := email.Data{
		CustomerName: "Ana Pérez",
		OrderID:      "a1b2c3d4", // id corto, igual que muestra el panel
		Items: []email.Item{
			{Name: "El Paraíso 92", Qty: 2, Line: email.FormatCOP(17000000)},
			{Name: "Gesha · Finca Buenos Aires", Qty: 1, Line: email.FormatCOP(3500000)},
		},
		Subtotal:   email.FormatCOP(20500000),
		Total:      email.FormatCOP(21192525),
		Fee:        email.FormatCOP(692525),
		GrindNote:  "Molido (media-fina) — Moka italiana",
		SupportURL: support,
	}

	variants := []struct {
		name string
		data email.Data
	}{
		{"order_created-wompi", func() email.Data {
			d := base
			d.Channel = "wompi"
			d.PaymentURL = "https://payments.wompi.co/redirect/a1b2c3d4"
			return d
		}()},
		{"order_created-manual", func() email.Data {
			d := base
			d.Channel = "manual"
			return d
		}()},
		{"order_paid", func() email.Data {
			d := base
			d.Fee = ""
			d.Total = email.FormatCOP(20500000)
			return d
		}()},
		{"order_delivered", func() email.Data {
			d := base
			d.Fee = ""
			d.Total = email.FormatCOP(20500000)
			d.Extra = "Guía: 1002349876 — Envías a Bogotá."
			return d
		}()},
	}

	for _, v := range variants {
		html, text, err := email.Render(shortName(v.name), v.data)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for name, body := range map[string]string{
			v.name + ".html": html,
			v.name + ".txt":  text,
		} {
			p := filepath.Join(out, name)
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println(p)
		}
	}
}

// shortName quita el sufijo de variante: order_created-wompi → order_created.
func shortName(name string) string {
	for _, base := range []string{"order_created", "order_paid", "order_delivered"} {
		if len(name) >= len(base) && name[:len(base)] == base {
			return base
		}
	}
	return name
}