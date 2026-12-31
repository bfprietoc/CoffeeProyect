package email

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFormatCOP(t *testing.T) {
	cases := map[int]string{
		0:         "$ 0",
		100:       "$ 100",
		92525:     "$ 92.525",
		3500000:   "$ 3.500.000",
		20500000:  "$ 20.500.000",
		100000000: "$ 100.000.000",
	}
	for cents, want := range cases {
		if got := FormatCOP(cents); got != want {
			t.Errorf("FormatCOP(%d) = %q, want %q", cents, got, want)
		}
	}
}

func sampleData() Data {
	return Data{
		CustomerName: "Ana Pérez",
		OrderID:      "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
		Items: []Item{
			{Name: "El Paraíso 92", Qty: 2, Line: FormatCOP(17000000)},
		},
		Subtotal:   FormatCOP(17000000),
		Fee:        FormatCOP(537435),
		Total:      FormatCOP(17537435),
		GrindNote:  "Molido (media-fina)",
		Channel:    "wompi",
		PaymentURL: "https://payments.wompi.co/redirect/x",
		SupportURL: "https://wa.me/573133398651",
	}
}

func TestRenderEscapesUserContent(t *testing.T) {
	d := sampleData()
	d.CustomerName = `<script>alert('x')</script> & "café"`
	html, text, err := Render("order_paid", d)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(html, "<script>") {
		t.Fatal("el HTML no debe contener <script> sin escapar")
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Fatal("el HTML debe escapar el nombre del cliente")
	}
	if !strings.Contains(text, "<script>") {
		t.Fatal("el texto alternativo va plano")
	}
}

func TestRenderAllTemplates(t *testing.T) {
	for _, name := range []string{"order_created", "order_paid", "order_delivered"} {
		html, text, err := Render(name, sampleData())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(html, "Beardtisan") {
			t.Errorf("%s: falta la marca en el HTML", name)
		}
		if !strings.Contains(text, "Beardtisan") {
			t.Errorf("%s: texto alternativo vacío o sin contenido", name)
		}
	}
}

func TestRenderCreatedPaymentBlockPerChannel(t *testing.T) {
	d := sampleData()
	d.Channel = "wompi"
	html, _, err := Render("order_created", d)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(html, "payments.wompi.co") {
		t.Fatal("canal wompi debe incluir el link de pago")
	}
	d.Channel = "manual"
	html, _, err = Render("order_created", d)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(html, "payments.wompi.co") {
		t.Fatal("canal manual no debe incluir link de wompi")
	}
	if !strings.Contains(html, "wa.me") {
		t.Fatal("canal manual debe incluir el link de WhatsApp")
	}
}

type fakeSender struct {
	mu     sync.Mutex
	sent   []Message
	failN  int // fallar las primeras N llamadas
	calls  int
}

func (f *fakeSender) Send(m Message) error {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	if n <= f.failN {
		return &fakeErr{}
	}
	f.mu.Lock()
	f.sent = append(f.sent, m)
	f.mu.Unlock()
	return nil
}

type fakeErr struct{}

func (e *fakeErr) Error() string { return "fallo simulado" }

func TestQueueRetriesOnce(t *testing.T) {
	s := &fakeSender{failN: 1}
	q := NewQueue(s, 4)
	q.Send(Message{To: "a@b.c", Subject: "s", HTML: "<p>h</p>", Text: "t"})
	q.Close()

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sent) != 1 {
		t.Fatalf("esperaba 1 correo entregado tras el reintento, got %d (calls=%d)", len(s.sent), s.calls)
	}
	if s.calls != 2 {
		t.Fatalf("esperaba 2 intentos (1 fallo + 1 éxito), got %d", s.calls)
	}
}

func TestQueueGivesUpAfterRetry(t *testing.T) {
	s := &fakeSender{failN: 10}
	q := NewQueue(s, 4)
	q.Send(Message{To: "a@b.c", Subject: "s"})
	q.Close()

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sent) != 0 {
		t.Fatalf("no debe entregar nada con fallos permanentes")
	}
	if s.calls != 2 {
		t.Fatalf("esperaba exactamente 2 intentos, got %d", s.calls)
	}
}

func TestQueueDoesNotBlockSender(t *testing.T) {
	block := make(chan struct{})
	sender := blockingSender{block: block}
	q := NewQueue(sender, 1)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 5; i++ {
			q.Send(Message{To: "a@b.c", Subject: "s"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Send bloqueó al emisor (debe ser fire-and-forget)")
	}
	close(block)
	q.Close()
}

type blockingSender struct {
	block chan struct{}
}

func (b blockingSender) Send(Message) error {
	<-b.block
	return nil
}

func TestResendSenderPayload(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s := ResendSender{APIKey: "re_test", From: "Beardtisan <pedidos@beardtisan.com>"}
	s.Client = srv.Client()
	// apuntar al servidor de prueba: el sender usa una URL fija, así que
	// envolvemos con un client que reescribe la URL.
	s.Client = &http.Client{
		Transport: rewriteTransport{base: srv.URL, next: srv.Client().Transport},
	}
	err := s.Send(Message{To: "a@b.c", Subject: "hola", HTML: "<p>h</p>", Text: "h"})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if gotAuth != "Bearer re_test" {
		t.Fatalf("auth header = %q", gotAuth)
	}
	if gotBody["from"] != "Beardtisan <pedidos@beardtisan.com>" {
		t.Fatalf("from = %v", gotBody["from"])
	}
	to, _ := gotBody["to"].([]any)
	if len(to) != 1 || to[0] != "a@b.c" {
		t.Fatalf("to = %v", gotBody["to"])
	}
}

type rewriteTransport struct {
	base string
	next http.RoundTripper
}

func (r rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.URL.Scheme = "http"
	req.URL.Host = strings.TrimPrefix(r.base, "http://")
	return r.next.RoundTrip(req)
}

func TestResendSenderFailsOnStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	s := ResendSender{APIKey: "k", Client: &http.Client{Transport: rewriteTransport{base: srv.URL, next: srv.Client().Transport}}}
	if err := s.Send(Message{To: "a@b.c", Subject: "s"}); err == nil {
		t.Fatal("esperaba error con status 500")
	}
}

func TestSenderFromEnvUnknown(t *testing.T) {
	t.Setenv("EMAIL_PROVIDER", "carrier-pigeon")
	if _, err := SenderFromEnv(); err == nil {
		t.Fatal("esperaba error con proveedor desconocido")
	}
	t.Setenv("EMAIL_PROVIDER", "off")
	if _, err := SenderFromEnv(); err != nil {
		t.Fatalf("off debe ser válido: %v", err)
	}
}