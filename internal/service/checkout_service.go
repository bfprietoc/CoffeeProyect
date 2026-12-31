package service

import (
	"coffeeproyect/internal/domain"
	"coffeeproyect/internal/email"
	"coffeeproyect/internal/event"
	"coffeeproyect/internal/store"
	"strings"
	"unicode/utf8"
)

type ValidationItem struct {
	CoffeeID     string `json:"coffee_id"`
	CoffeeName   string `json:"coffee_name"`
	RequestedQty int    `json:"quantity"`
	StockBags    int    `json:"stock_bags"`
	Available    bool   `json:"available"`
}

type ValidationResult struct {
	Items       []ValidationItem `json:"items"`
	TotalCents  int              `json:"total_cents"`
	// GatewayFeeCents es la ESTIMACIÓN del recargo si el cliente paga por wompi
	// (el valor final lo fija el backend al crear la orden).
	GatewayFeeCents int    `json:"gateway_fee_cents"`
	Currency        string `json:"currency"`
	CanCheckout     bool   `json:"can_checkout"`
}

type CheckoutService struct {
	cartStore   store.CartStore
	coffeeStore store.CoffeeStore
	orderStore  store.OrderStore
	userStore   store.UserStore
	publisher   event.Publisher // nil = no event publishing
	coffeeSvc   *CoffeeService  // nil = no cache invalidation

	// Recargo de pasarela (ver domain.GatewayFee). Zero values = sin recargo.
	feePct   float64
	feeFixed int

	// Correos transaccionales (EMAILS_PLAN): cola nil = desactivados.
	mail    *email.Queue
	siteURL string
	waNumber string
}

// WithGatewayFee fija el recargo de pasarela aplicado al canal wompi
// (pct en porcentaje, fixed en centavos COP).
// WithMailer activa los correos transaccionales del pedido (creado/pagado/
// entregado). queue nil = desactivado.
func (s *CheckoutService) WithMailer(q *email.Queue, siteURL, waNumber string) *CheckoutService {
	s.mail, s.siteURL, s.waNumber = q, siteURL, waNumber
	return s
}

func (s *CheckoutService) WithGatewayFee(pct float64, fixed int) *CheckoutService {
	s.feePct = pct
	s.feeFixed = fixed
	return s
}

// WithCoffeeService enables catalog cache invalidation when stock changes.
func (s *CheckoutService) WithCoffeeService(cs *CoffeeService) *CheckoutService {
	s.coffeeSvc = cs
	return s
}

func NewCheckoutService(
	cart store.CartStore,
	coffee store.CoffeeStore,
	orders store.OrderStore,
	users store.UserStore,
) *CheckoutService {
	return &CheckoutService{
		cartStore:   cart,
		coffeeStore: coffee,
		orderStore:  orders,
		userStore:   users,
	}
}

func (s *CheckoutService) WithPublisher(p event.Publisher) *CheckoutService {
	s.publisher = p
	return s
}

// Validate checks every cart item against current stock without writing anything.
func (s *CheckoutService) Validate(userID string) (ValidationResult, error) {
	items, err := s.cartStore.GetItems(userID)
	if err != nil {
		return ValidationResult{}, err
	}

	result := ValidationResult{
		Items:    make([]ValidationItem, 0, len(items)),
		Currency: "COP",
	}
	canCheckout := len(items) > 0

	for _, ci := range items {
		coffee, err := s.coffeeStore.GetByID(ci.CoffeeID)
		vi := ValidationItem{
			CoffeeID:     ci.CoffeeID,
			CoffeeName:   ci.CoffeeName,
			RequestedQty: ci.Quantity,
		}
		if err == nil {
			vi.StockBags = coffee.StockBags
			vi.Available = coffee.Available && coffee.StockBags >= ci.Quantity && !coffee.Archived
			if vi.Available {
				result.TotalCents += ci.Quantity * coffee.PriceCents
			} else {
				canCheckout = false
			}
		} else {
			canCheckout = false
		}
		result.Items = append(result.Items, vi)
	}
	result.CanCheckout = canCheckout
	result.GatewayFeeCents = domain.GatewayFee(result.TotalCents, s.feePct, s.feeFixed)
	return result, nil
}

// PlaceOrder validates stock, creates the order atomically, and clears the cart.
// channel selects how the order will be paid (wompi | manual_whatsapp); an
// empty channel falls back to the manual one (longer sweeper TTL).
// PlaceOrder crea la orden. grindNote es texto libre opcional del checkout
// (molienda): se sanitiza (colapsa saltos de línea y espacios) y se rechaza
// si supera 200 runas; vacío queda NULL en la orden.
func (s *CheckoutService) PlaceOrder(userID, addressID string, channel domain.PaymentChannel, grindNote string) (domain.Order, error) {
	items, err := s.cartStore.GetItems(userID)
	if err != nil {
		return domain.Order{}, err
	}
	if len(items) == 0 {
		return domain.Order{}, domain.ErrCartEmpty
	}

	addr, err := s.findAddress(userID, addressID)
	if err != nil {
		return domain.Order{}, err
	}

	orderItems := make([]domain.OrderItem, 0, len(items))
	totalCents := 0
	for _, ci := range items {
		coffee, err := s.coffeeStore.GetByID(ci.CoffeeID)
		if err != nil {
			return domain.Order{}, err
		}
		if coffee.Archived {
			return domain.Order{}, domain.ErrCoffeeArchived
		}
		if !coffee.Available || coffee.StockBags < ci.Quantity {
			return domain.Order{}, domain.ErrInsufficientStock
		}
		orderItems = append(orderItems, domain.OrderItem{
			CoffeeID:       ci.CoffeeID,
			CoffeeName:     coffee.Name,
			Quantity:       ci.Quantity,
			UnitPriceCents: coffee.PriceCents,
		})
		totalCents += ci.Quantity * coffee.PriceCents
	}

	// Sanitiza la nota de molienda: colapsa saltos de línea/espacios en uno
	// solo y rechaza textos de más de 200 runas.
	sanitized := strings.Join(strings.Fields(grindNote), " ")
	if utf8.RuneCountInString(sanitized) > 200 {
		return domain.Order{}, domain.ErrGrindNoteTooLong
	}

	order := domain.Order{
		UserID:          userID,
		Items:           orderItems,
		ShippingStreet:  addr.Street,
		ShippingCity:    addr.City,
		ShippingDept:    addr.Department,
		ShippingCountry: addr.Country,
		Currency:        "COP",
		Status:          domain.OrderStatusConfirmed,
	}
	if channel == "" {
		channel = domain.PaymentChannelDefault
	}
	order.PaymentChannel = channel
	if sanitized != "" {
		order.GrindNote = &sanitized
	}

	// Snapshot del comprador: la orden guarda nombre y correo del momento
	// (best-effort: si el usuario no se puede leer, la orden queda sin dato).
	if s.userStore != nil {
		if u, err := s.userStore.GetByID(userID); err == nil {
			order.CustomerName = &u.Name
			order.CustomerEmail = &u.Email
		}
	}

	// Recargo de pasarela solo en canal wompi: el monto cobrado gross-up el
	// costo de la comisión para que el neto sea el subtotal del catálogo.
	if channel == domain.PaymentChannelWompi {
		order.GatewayFeeCents = domain.GatewayFee(totalCents, s.feePct, s.feeFixed)
	}
	order.TotalCents = totalCents + order.GatewayFeeCents

	created, err := s.orderStore.Create(order)
	if err != nil {
		return domain.Order{}, err
	}

	// Correo de pedido recibido (best-effort: nunca falla el pedido).
	if s.mail != nil {
		if m, err := email.Created(created, s.siteURL, s.waNumber); err == nil {
			s.mail.Send(m)
		}
	}

	// invalidate catalog cache: stock changed for the ordered coffees
	if s.coffeeSvc != nil {
		for _, it := range orderItems {
			s.coffeeSvc.InvalidateProduct(it.CoffeeID)
		}
	}

	// best-effort cart clear
	_ = s.cartStore.Clear(userID)

	if s.publisher != nil {
		_ = s.publisher.Publish(event.TopicOrderCreated, event.OrderPayload{
			OrderID: created.ID,
			UserID:  userID,
		})
	}

	return created, nil
}

func (s *CheckoutService) findAddress(userID, addressID string) (domain.Address, error) {
	addresses, err := s.userStore.GetAddresses(userID)
	if err != nil {
		return domain.Address{}, err
	}
	for _, a := range addresses {
		if a.ID == addressID {
			return a, nil
		}
	}
	return domain.Address{}, domain.ErrNotFound
}
