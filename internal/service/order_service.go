package service

import (
	"coffeeproyect/internal/domain"
	"coffeeproyect/internal/email"
	"coffeeproyect/internal/event"
	"coffeeproyect/internal/store"
	"time"
)

type OrderService struct {
	orderStore store.OrderStore
	publisher  event.Publisher
	coffeeSvc  *CoffeeService // nil = no cache invalidation
	mail       *email.Queue   // nil = correos desactivados
	waNumber   string
}

func NewOrderService(orders store.OrderStore) *OrderService {
	return &OrderService{orderStore: orders}
}

func (s *OrderService) WithPublisher(p event.Publisher) *OrderService {
	s.publisher = p
	return s
}

// WithMailer activa los correos transaccionales (pagado/entregado).
func (s *OrderService) WithMailer(q *email.Queue, waNumber string) *OrderService {
	s.mail, s.waNumber = q, waNumber
	return s
}

// sendMail encola un correo best-effort: los errores ya se loguean dentro
// del paquete email; un fallo nunca propaga al flujo del pedido.
func (s *OrderService) sendMail(build func() (email.Message, error)) {
	if s.mail == nil {
		return
	}
	if m, err := build(); err == nil {
		s.mail.Send(m)
	}
}

// WithCoffeeService enables catalog cache invalidation when stock changes.
func (s *OrderService) WithCoffeeService(cs *CoffeeService) *OrderService {
	s.coffeeSvc = cs
	return s
}

func (s *OrderService) GetByID(id, userID string) (domain.Order, error) {
	return s.orderStore.GetByIDAndUser(id, userID)
}

func (s *OrderService) ListByUser(userID string) ([]domain.Order, error) {
	return s.orderStore.ListByUser(userID)
}

func (s *OrderService) ListAll(statusFilter string, limit, offset int) ([]domain.Order, error) {
	return s.orderStore.ListAll(statusFilter, limit, offset)
}

func (s *OrderService) UpdateStatus(id string, status domain.OrderStatus, trackingNumber *string) (domain.Order, error) {
	// Business rule: an order can only enter the queue for preparation once
	// it has been paid. (Orders created before payment tracking are marked
	// paid by migration, so existing flows keep working.)
	var prev domain.Order
	hasPrev := false
	if status == domain.OrderStatusProcessing || status == domain.OrderStatusDelivered {
		current, err := s.orderStore.GetByID(id)
		if err != nil {
			return domain.Order{}, err
		}
		prev, hasPrev = current, true
		if status == domain.OrderStatusProcessing && current.PaymentStatus != domain.PaymentStatusPaid {
			return domain.Order{}, domain.ErrPaymentRequired
		}
	}
	order, err := s.orderStore.UpdateStatus(id, status, trackingNumber)
	if err != nil {
		return domain.Order{}, err
	}
	// Correo de cierre solo en la transición hacia entregado.
	if status == domain.OrderStatusDelivered && hasPrev && prev.Status != domain.OrderStatusDelivered {
		s.sendMail(func() (email.Message, error) { return email.Delivered(order, s.waNumber) })
	}
	if s.publisher != nil {
		switch status {
		case domain.OrderStatusShipped:
			_ = s.publisher.Publish(event.TopicOrderShipped, event.OrderPayload{
				OrderID: order.ID, UserID: order.UserID,
			})
		case domain.OrderStatusDelivered:
			_ = s.publisher.Publish(event.TopicOrderDelivered, event.OrderPayload{
				OrderID: order.ID, UserID: order.UserID,
			})
		}
	}
	return order, nil
}

func (s *OrderService) Cancel(orderID, userID string) (domain.Order, error) {
	order, err := s.orderStore.Cancel(orderID, userID)
	if err != nil {
		return domain.Order{}, err
	}

	// invalidate catalog cache: stock was restored for the order's coffees
	if s.coffeeSvc != nil {
		for _, it := range order.Items {
			s.coffeeSvc.InvalidateProduct(it.CoffeeID)
		}
	}

	if s.publisher != nil {
		_ = s.publisher.Publish(event.TopicOrderCancelled, event.OrderPayload{
			OrderID: order.ID,
			UserID:  order.UserID,
		})
	}

	return order, nil
}

// CancelAdmin cancels an order without the ownership check (admin panel or
// the auto-cancel sweeper). Mirrors Cancel: stock is restored atomically.
func (s *OrderService) CancelAdmin(orderID string) (domain.Order, error) {
	order, err := s.orderStore.CancelAnyone(orderID)
	if err != nil {
		return domain.Order{}, err
	}

	// invalidate catalog cache: stock was restored for the order's coffees
	if s.coffeeSvc != nil {
		for _, it := range order.Items {
			s.coffeeSvc.InvalidateProduct(it.CoffeeID)
		}
	}

	if s.publisher != nil {
		_ = s.publisher.Publish(event.TopicOrderCancelled, event.OrderPayload{
			OrderID: order.ID,
			UserID:  order.UserID,
		})
	}

	return order, nil
}

// MarkPaid marks an order as paid manually (admin panel). The payment
// provider is recorded as "manual" so the ledger stays traceable. The
// order's status is untouched — the admin advances it explicitly.
func (s *OrderService) MarkPaid(orderID string) (domain.Order, error) {
	order, err := s.orderStore.GetByID(orderID)
	if err != nil {
		return domain.Order{}, err
	}
	if order.Status == domain.OrderStatusCancelled {
		return domain.Order{}, domain.ErrPaymentUnavailable
	}
	if order.PaymentStatus == domain.PaymentStatusPaid {
		return domain.Order{}, domain.ErrPaymentAlreadyPaid
	}

	paidAt := time.Now().UTC()
	provider := "manual"
	updated, err := s.orderStore.UpdatePayment(orderID, domain.PaymentPatch{
		SetStatus: true,
		Status:    domain.PaymentStatusPaid,
		SetPaidAt: true,
		PaidAt:    &paidAt,
		Provider:  &provider,
	})
	if err != nil {
		return domain.Order{}, err
	}
	// Comprobante de pago (solo en la transición: la guardia de arriba
	// impide marcar pagada dos veces).
	s.sendMail(func() (email.Message, error) { return email.Paid(updated, s.waNumber) })
	return updated, nil
}

// DeleteAdminOrder hard-deleta una orden (limpieza del panel admin).
func (s *OrderService) DeleteAdminOrder(id string) error {
	return s.orderStore.DeleteOrder(id)
}
