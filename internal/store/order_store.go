package store

import (
	"coffeeproyect/internal/domain"
	"time"
)

type OrderStore interface {
	// Create atomically deducts stock for each item and inserts the order.
	// Returns ErrInsufficientStock if any item has insufficient stock.
	Create(order domain.Order) (domain.Order, error)

	GetByID(id string) (domain.Order, error)
	GetByIDAndUser(id, userID string) (domain.Order, error)
	ListByUser(userID string) ([]domain.Order, error)
	// ListAll is for admin — statusFilter empty means all statuses.
	ListAll(statusFilter string, limit, offset int) ([]domain.Order, error)

	// Cancel atomically restores stock and marks the order as cancelled.
	// Returns ErrNotFound if order doesn't exist or doesn't belong to userID.
	// Returns ErrOrderNotCancellable if the current status disallows it.
	Cancel(orderID, userID string) (domain.Order, error)

	// CancelAnyone is the admin/sweeper variant of Cancel: same atomic
	// stock restore, but does not require ownership.
	CancelAnyone(orderID string) (domain.Order, error)

	// ListUnpaidOlderThan returns confirmed orders still pending payment
	// whose created_at is older than cutoff.
	ListUnpaidOlderThan(cutoff time.Time) ([]domain.Order, error)

	// UpdateStatus is for admin use. trackingNumber may be nil.
	UpdateStatus(id string, status domain.OrderStatus, trackingNumber *string) (domain.Order, error)

	// GetByPaymentReference finds an order by its payment attempt reference.
	GetByPaymentReference(reference string) (domain.Order, error)

	// UpdatePayment replaces the payment fields of an order (see domain.PaymentPatch).
	UpdatePayment(id string, patch domain.PaymentPatch) (domain.Order, error)

	// DeleteOrder hard-deletes an order (order_items cascade). Herramienta de
	// limpieza del panel admin para datos de prueba; no toca el stock ni el
	// registro externo de la pasarela.
	DeleteOrder(id string) error
}
