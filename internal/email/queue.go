package email

import (
	"log"
	"sync"
	"time"
)

// Queue entrega correos sin bloquear a quien dispara: canal bufferizado +
// un worker con un reintento (backoff corto). Un fallo final se loguea y
// nunca se propaga: el pedido/webhook no puede fallar por correo.
type Queue struct {
	ch   chan Message
	wg   sync.WaitGroup
	once sync.Once
}

// NewQueue arranca el worker. buf es el tamaño del canal bufferizado.
func NewQueue(s Sender, buf int) *Queue {
	if buf <= 0 {
		buf = 32
	}
	q := &Queue{ch: make(chan Message, buf)}
	q.wg.Add(1)
	go q.work(s)
	return q
}

// Send encola sin bloquear: si el canal está lleno, el correo se descarta
// con un log (mejor perder un comprobante que frenar un pedido).
func (q *Queue) Send(m Message) {
	select {
	case q.ch <- m:
	default:
		log.Printf("email dropped (queue full) to=%s subject=%q", m.To, m.Subject)
	}
}

func (q *Queue) work(s Sender) {
	defer q.wg.Done()
	for m := range q.ch {
		sendWithRetry(s, m)
	}
}

// sendWithRetry intenta dos veces con backoff corto; el último fallo se
// loguea como "email send failed".
func sendWithRetry(s Sender, m Message) {
	const attempts = 2
	var err error
	for i := 0; i < attempts; i++ {
		if err = s.Send(m); err == nil {
			return
		}
		log.Printf("email send failed (intento %d/%d) to=%s subject=%q: %v",
			i+1, attempts, m.To, m.Subject, err)
		if i < attempts-1 {
			time.Sleep(500 * time.Millisecond)
		}
	}
}

// Close drena el canal y espera al worker (shutdown limpio en tests/deploy).
func (q *Queue) Close() {
	q.once.Do(func() { close(q.ch) })
	q.wg.Wait()
}