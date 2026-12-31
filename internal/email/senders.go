package email

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"log"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"time"
)

// LogSender escribe el correo completo al log: verificación rápida en dev
// sin servidor SMTP.
type LogSender struct{}

func (LogSender) Send(m Message) error {
	log.Printf("email to=%s subject=%q text=%d bytes html=%d bytes",
		m.To, m.Subject, len(m.Text), len(m.HTML))
	return nil
}

// NoopSender descarta todo: kill-switch (EMAIL_PROVIDER=off).
type NoopSender struct{}

func (NoopSender) Send(Message) error { return nil }

// SMTPSender entrega por un relay SMTP (Mailpit en dev; Resend SMTP,
// Mailgun, Brevo, Postmark o SES en prod). Puerto 465 = TLS implícito,
// cualquier otro = STARTTLS.
type SMTPSender struct {
	Host      string
	Port      int
	User      string
	Pass      string
	From      string
	DialTimeout time.Duration
}

const mimeBoundary = "=_beardtisan_alternative_"

// BuildMIME arma el mensaje multipart/alternative plain + HTML con los
// headers RFC 5322 (subject codificado Q-encoding por los acentos).
func BuildMIME(m Message, from string) ([]byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.SetBoundary(mimeBoundary)
	pt, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"text/plain; charset=UTF-8"},
	})
	if err != nil {
		return nil, fmt.Errorf("build mime plain: %w", err)
	}
	if _, err := pt.Write([]byte(m.Text)); err != nil {
		return nil, fmt.Errorf("build mime plain: %w", err)
	}
	ht, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"text/html; charset=UTF-8"},
	})
	if err != nil {
		return nil, fmt.Errorf("build mime html: %w", err)
	}
	if _, err := ht.Write([]byte(m.HTML)); err != nil {
		return nil, fmt.Errorf("build mime html: %w", err)
	}
	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("build mime close: %w", err)
	}

	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\n", from)
	fmt.Fprintf(&msg, "To: %s\r\n", m.To)
	fmt.Fprintf(&msg, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", m.Subject))
	fmt.Fprintf(&msg, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&msg, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&msg, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", mimeBoundary)
	msg.Write(body.Bytes())
	return msg.Bytes(), nil
}

func (s SMTPSender) Send(m Message) error {
	if s.Host == "" {
		return fmt.Errorf("smtp: host vacío")
	}
	port := s.Port
	if port == 0 {
		port = 587
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(port))
	timeout := s.DialTimeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return fmt.Errorf("smtp dial %s: %w", addr, err)
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("smtp client: %w", err)
	}
	defer c.Close()

	if port == 465 {
		tlsConn, terr := upgradeTLS(conn, s.Host, timeout)
		if terr != nil {
			return fmt.Errorf("smtp tls: %w", terr)
		}
		c, err = smtp.NewClient(tlsConn, s.Host)
		if err != nil {
			return fmt.Errorf("smtp tls client: %w", err)
		}
		defer c.Close()
	} else if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: s.Host}); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if s.User != "" {
		auth := smtp.PlainAuth("", s.User, s.Pass, s.Host)
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	body, err := BuildMIME(m, s.From)
	if err != nil {
		return err
	}
	if err := c.Mail(strings.TrimPrefix(s.From, "<")); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := c.Rcpt(m.To); err != nil {
		return fmt.Errorf("smtp rcpt: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	return c.Quit()
}

// upgradeTLS hace el handshake TLS sobre una conexión ya abierta (465) o
// sobre la misma conexión que luego envuelve StartTLS (587).
func upgradeTLS(conn net.Conn, host string, timeout time.Duration) (*tls.Conn, error) {
	tc := tls.Client(conn, &tls.Config{ServerName: host})
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := tc.Handshake(); err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return tc, nil
}

// ResendSender entrega por la API HTTP de Resend (sin dependencias nuevas).
type ResendSender struct {
	APIKey string
	From   string
	Client *http.Client
}

const resendAPIURL = "https://api.resend.com/emails"

func (s ResendSender) Send(m Message) error {
	if s.APIKey == "" {
		return fmt.Errorf("resend: API key vacía")
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	payload := fmt.Sprintf(
		`{"from":%q,"to":[%q],"subject":%q,"html":%q,"text":%q}`,
		s.From, m.To, m.Subject, m.HTML, m.Text,
	)
	req, err := http.NewRequest(http.MethodPost, resendAPIURL, strings.NewReader(payload))
	if err != nil {
		return fmt.Errorf("resend request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("resend send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("resend send: status %d", resp.StatusCode)
	}
	return nil
}

// SenderFromEnv construye el Sender según EMAIL_PROVIDER:
// resend | smtp | log | off (default off, con warning).
func SenderFromEnv() (Sender, error) {
	from := os.Getenv("EMAIL_FROM")
	if from == "" {
		from = "Beardtisan <pedidos@beardtisan.com>"
	}
	switch strings.ToLower(os.Getenv("EMAIL_PROVIDER")) {
	case "resend":
		return ResendSender{
			APIKey: os.Getenv("RESEND_API_KEY"),
			From:   from,
		}, nil
	case "smtp":
		port, _ := strconv.Atoi(os.Getenv("SMTP_PORT"))
		return SMTPSender{
			Host: os.Getenv("SMTP_HOST"),
			Port: port,
			User: os.Getenv("SMTP_USER"),
			Pass: os.Getenv("SMTP_PASS"),
			From: from,
		}, nil
	case "log":
		return LogSender{}, nil
	case "off", "":
		log.Printf("email: EMAIL_PROVIDER no definido → correos desactivados (off)")
		return NoopSender{}, nil
	default:
		return nil, fmt.Errorf("email: EMAIL_PROVIDER desconocido %q", os.Getenv("EMAIL_PROVIDER"))
	}
}