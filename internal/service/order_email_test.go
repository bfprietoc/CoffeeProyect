package service

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"coffeeproyect/internal/domain"
	"coffeeproyect/internal/email"
	memstore "coffeeproyect/internal/store/memory"
)

// smtpSink es un servidor SMTP mínimo que captura los mensajes en el cable:
// verifica todo el camino de entrega (cola → SMTPSender → formato wire →
// parseo net/mail) sin servicios externos.
type smtpSink struct {
	ln   net.Listener
	mu   sync.Mutex
	msgs [][]byte
}

func newSMTPSink(t *testing.T) *smtpSink {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &smtpSink{ln: ln}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(conn)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return s
}

func (s *smtpSink) handle(conn net.Conn) {
	defer conn.Close()
	w := bufio.NewWriter(conn)
	r := bufio.NewReader(conn)
	fmt.Fprintln(w, "220 sink ready")
	w.Flush()
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		upper := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			fmt.Fprintln(w, "250 sink")
		case strings.HasPrefix(upper, "DATA"):
			fmt.Fprintln(w, "354 End data with <CR><LF>.<CR><LF>")
			w.Flush() // sin esto el client espera el 354 y el sink el body: deadlock
			var payload strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(l, "\r\n") == "." {
					break
				}
				payload.WriteString(l)
			}
			s.mu.Lock()
			s.msgs = append(s.msgs, []byte(payload.String()))
			s.mu.Unlock()
			fmt.Fprintln(w, "250 OK")
		case strings.HasPrefix(upper, "QUIT"):
			fmt.Fprintln(w, "221 Bye")
			w.Flush()
			return
		default:
			fmt.Fprintln(w, "250 OK")
		}
		w.Flush()
	}
}

func (s *smtpSink) port() int {
	_, p, _ := net.SplitHostPort(s.ln.Addr().String())
	n, _ := strconv.Atoi(p)
	return n
}

// waitCount espera hasta n mensajes capturados (timeout 5 s) y los devuelve.
func (s *smtpSink) waitCount(n int) [][]byte {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		c := len(s.msgs)
		s.mu.Unlock()
		if c >= n {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.msgs...)
}

// parseMail deserializa un mensaje capturado y devuelve sus partes
// (content-type → cuerpo) para asserts de contenido.
func parseMail(t *testing.T, raw []byte) (*mail.Message, map[string]string) {
	t.Helper()
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("read mime: %v", err)
	}
	parts := map[string]string{}
	mediaType, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("parse content-type: %v", err)
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(m.Body, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("next part: %v", err)
			}
			body, _ := io.ReadAll(p)
			ct := p.Header.Get("Content-Type")
			if i := strings.Index(ct, ";"); i >= 0 {
				ct = ct[:i]
			}
			parts[strings.TrimSpace(ct)] = string(body)
		}
	} else {
		body, _ := io.ReadAll(m.Body)
		parts[mediaType] = string(body)
	}
	return m, parts
}

// newEmailStack arma checkout + order services sobre memory stores con la
// cola de correo apuntando al sink SMTP local.
func newEmailStack(t *testing.T) (
	checkout *CheckoutService,
	orders *OrderService,
	queue *email.Queue,
	sink *smtpSink,
	cart *memstore.CartStore,
	userID string,
	addressID string,
) {
	t.Helper()
	sink = newSMTPSink(t)
	cartStore := memstore.NewCartStore()
	coffeeStore := memstore.NewCoffeeStore()
	orderStore := memstore.NewOrderStore()
	userStore := memstore.NewUserStore()

	u, _ := userStore.Create(domain.User{
		Name: "Ana Pérez", Email: "ana@example.com", PasswordHash: "x",
	})
	addr, _ := userStore.AddAddress(domain.Address{
		UserID: u.ID, Label: "casa", Street: "Calle 1",
		City: "Bogotá", Department: "Cundi", Country: "CO",
	})

	q := email.NewQueue(email.SMTPSender{
		Host: "127.0.0.1",
		Port: sink.port(),
		From: "Beardtisan <pedidos@beardtisan.com>",
	}, 8)
	t.Cleanup(q.Close)

	checkout = NewCheckoutService(cartStore, coffeeStore, orderStore, userStore).
		WithMailer(q, "https://beardtisan.com", "573133398651")
	orders = NewOrderService(orderStore).WithMailer(q, "573133398651")
	return checkout, orders, q, sink, cartStore, u.ID, addr.ID
}

func decodedSubject(t *testing.T, m *mail.Message) string {
	t.Helper()
	var dec mime.WordDecoder
	s, err := dec.DecodeHeader(m.Header.Get("Subject"))
	if err != nil {
		t.Fatalf("decode subject: %v", err)
	}
	return s
}

func placeOne(t *testing.T, checkout *CheckoutService, cart *memstore.CartStore,
	userID, addressID string, channel domain.PaymentChannel,
) domain.Order {
	t.Helper()
	cart.AddItem(userID, domain.CartItem{
		CoffeeID: availCoffeeID, CoffeeName: "El Paraíso 92",
		Quantity: 1, UnitPriceCents: 8500000,
	})
	order, err := checkout.PlaceOrder(userID, addressID, channel, "Molido (media)")
	if err != nil {
		t.Fatalf("place order: %v", err)
	}
	return order
}

// TestOrderEmailsEndToEnd recorre el ciclo completo del pedido (creado →
// pagado → entregado) y verifica los tres correos en el cable SMTP local.
func TestOrderEmailsEndToEnd(t *testing.T) {
	checkout, orders, _, sink, cart, userID, addressID := newEmailStack(t)

	order := placeOne(t, checkout, cart, userID, addressID, domain.PaymentChannelManual)

	msgs := sink.waitCount(1)
	if len(msgs) != 1 {
		t.Fatalf("esperaba 1 correo tras crear el pedido, got %d", len(msgs))
	}
	m, parts := parseMail(t, msgs[0])
	subject := decodedSubject(t, m)
	if m.Header.Get("To") != "ana@example.com" {
		t.Errorf("destinatario = %q", m.Header.Get("To"))
	}
	if !strings.Contains(subject, "Recibimos tu pedido") {
		t.Errorf("subject = %q", subject)
	}
	html := parts["text/html"]
	if !strings.Contains(html, "pendiente de pago") {
		t.Error("el correo de creado debe decir pendiente de pago")
	}
	if !strings.Contains(html, "wa.me/573133398651") {
		t.Error("canal manual debe incluir el link de WhatsApp")
	}
	if !strings.Contains(parts["text/plain"], "pendiente de pago") {
		t.Error("falta la parte texto alternativo")
	}

	if _, err := orders.MarkPaid(order.ID); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	msgs = sink.waitCount(2)
	if len(msgs) != 2 {
		t.Fatalf("esperaba 2 correos tras pagar, got %d", len(msgs))
	}
	m, parts = parseMail(t, msgs[1])
	subject = decodedSubject(t, m)
	if !strings.Contains(subject, "Pago recibido") {
		t.Errorf("subject pago = %q", subject)
	}
	if !strings.Contains(parts["text/html"], email.FormatCOP(order.TotalCents)) {
		t.Error("el comprobante debe mostrar el total pagado")
	}

	tracking := "GUIA-777"
	if _, err := orders.UpdateStatus(order.ID, domain.OrderStatusDelivered, &tracking); err != nil {
		t.Fatalf("update status: %v", err)
	}
	msgs = sink.waitCount(3)
	if len(msgs) != 3 {
		t.Fatalf("esperaba 3 correos tras entregar, got %d", len(msgs))
	}
	m, parts = parseMail(t, msgs[2])
	subject = decodedSubject(t, m)
	if !strings.Contains(subject, "entregado") {
		t.Errorf("subject entregado = %q", subject)
	}
	if !strings.Contains(parts["text/html"], "GUIA-777") {
		t.Error("el correo de entregado debe incluir la guía")
	}
}

// TestOrderEmailWompiCreatedLink: en canal wompi el correo de creado enlaza
// a la página de la orden (donde está el botón de pago), no a WhatsApp.
func TestOrderEmailWompiCreatedLink(t *testing.T) {
	checkout, _, _, sink, cart, userID, addressID := newEmailStack(t)

	order := placeOne(t, checkout, cart, userID, addressID, domain.PaymentChannelWompi)

	msgs := sink.waitCount(1)
	if len(msgs) != 1 {
		t.Fatalf("esperaba 1 correo, got %d", len(msgs))
	}
	_, parts := parseMail(t, msgs[0])
	want := "https://beardtisan.com/orders/" + order.ID
	if !strings.Contains(parts["text/html"], want) {
		t.Errorf("el correo wompi debe enlazar %s", want)
	}
	if strings.Contains(parts["text/html"], "wa.me") {
		t.Error("canal wompi no debe ofrecer WhatsApp para pagar")
	}
}

// TestOrderEmailIdempotentPaid: marcar pagada dos veces no duplica el
// comprobante (la guardia del servicio lo impide y ningún correo sale).
func TestOrderEmailIdempotentPaid(t *testing.T) {
	checkout, orders, _, sink, cart, userID, addressID := newEmailStack(t)

	order := placeOne(t, checkout, cart, userID, addressID, domain.PaymentChannelManual)
	sink.waitCount(1)
	if _, err := orders.MarkPaid(order.ID); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	sink.waitCount(2)
	if _, err := orders.MarkPaid(order.ID); err == nil {
		t.Fatal("marcar pagada dos veces debe fallar")
	}
	time.Sleep(300 * time.Millisecond)
	sink.mu.Lock()
	got := len(sink.msgs)
	sink.mu.Unlock()
	if got != 2 {
		t.Fatalf("no debe haber correos extra tras el segundo mark-paid, got %d", got)
	}
}