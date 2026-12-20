package handler

import (
	"coffeeproyect/internal/domain"
	"coffeeproyect/internal/service"
	"coffeeproyect/internal/store"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
)

type AdminHandler struct {
	stockSvc  *service.StockService
	orderSvc  *service.OrderService
	coffeeSvc *service.CoffeeService
}

func NewAdminHandler(stock *service.StockService, orders *service.OrderService) *AdminHandler {
	return &AdminHandler{stockSvc: stock, orderSvc: orders}
}

func (h *AdminHandler) WithCoffeeService(coffee *service.CoffeeService) *AdminHandler {
	h.coffeeSvc = coffee
	return h
}

// POST /admin/coffees
func (h *AdminHandler) CreateCoffee(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name         string   `json:"name"`
		Process      string   `json:"process"`
		RoastLevel   string   `json:"roast_level"`
		Description  string   `json:"description"`
		TastingNotes []string `json:"tasting_notes"`
		BagSizeGrams int      `json:"bag_size_grams"`
		PriceCents   int      `json:"price_cents"`
		Currency     string   `json:"currency"`
		StockBags    int      `json:"stock_bags"`
		ProducerName string   `json:"producer_name"`
		FarmName     string   `json:"farm_name"`
		FarmCountry  string   `json:"farm_country"`
		FarmRegion   string   `json:"farm_region"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body", "BAD_REQUEST")
		return
	}

	input := domain.Coffee{
		Name:         req.Name,
		Process:      req.Process,
		RoastLevel:   req.RoastLevel,
		Description:  req.Description,
		TastingNotes: req.TastingNotes,
		BagSizeGrams: req.BagSizeGrams,
		PriceCents:   req.PriceCents,
		Currency:     req.Currency,
		StockBags:    req.StockBags,
		Producer:     domain.Producer{Name: req.ProducerName},
		Farm:         domain.Farm{Name: req.FarmName, Country: req.FarmCountry, Region: req.FarmRegion},
	}

	created, err := h.coffeeSvc.Create(input)
	if errors.Is(err, domain.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, "name, process, roast_level and price_cents are required", "BAD_REQUEST")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// PUT /admin/coffees/{id}
func (h *AdminHandler) UpdateCoffee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req struct {
		Name         string   `json:"name"`
		Process      string   `json:"process"`
		RoastLevel   string   `json:"roast_level"`
		Description  string   `json:"description"`
		TastingNotes []string `json:"tasting_notes"`
		BagSizeGrams int      `json:"bag_size_grams"`
		PriceCents   int      `json:"price_cents"`
		Currency     string   `json:"currency"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body", "BAD_REQUEST")
		return
	}

	input := domain.Coffee{
		Name:         req.Name,
		Process:      req.Process,
		RoastLevel:   req.RoastLevel,
		Description:  req.Description,
		TastingNotes: req.TastingNotes,
		BagSizeGrams: req.BagSizeGrams,
		PriceCents:   req.PriceCents,
		Currency:     req.Currency,
	}

	updated, err := h.coffeeSvc.Update(id, input)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "coffee not found", "NOT_FOUND")
		return
	}
	if errors.Is(err, domain.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, "name, process, roast_level and price_cents are required", "BAD_REQUEST")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// DELETE /admin/coffees/{id}
func (h *AdminHandler) DeleteCoffee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	err := h.coffeeSvc.Delete(id)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "coffee not found", "NOT_FOUND")
		return
	}
	if errors.Is(err, domain.ErrCoffeeHasOrders) {
		writeError(w, http.StatusConflict, "coffee has orders and cannot be deleted", "CONFLICT")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /admin/coffees/{id}/stock
func (h *AdminHandler) GetStock(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	if h.coffeeSvc != nil {
		if _, err := h.coffeeSvc.GetByID(id); errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "coffee not found", "NOT_FOUND")
			return
		}
	}

	n, err := h.stockSvc.GetStock(id)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "coffee not found", "NOT_FOUND")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}

	movements, err := h.stockSvc.GetMovements(id)
	if err != nil {
		writeInternalError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"coffee_id":  id,
		"stock_bags": n,
		"movements":  movements,
	})
}

// PATCH /admin/coffees/{id}/stock
func (h *AdminHandler) AdjustStock(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req struct {
		Operation string `json:"operation"` // "add" or "subtract"
		Quantity  int    `json:"quantity"`
		Note      string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body", "BAD_REQUEST")
		return
	}
	if req.Quantity <= 0 {
		writeError(w, http.StatusBadRequest, "quantity must be positive", "BAD_REQUEST")
		return
	}
	if req.Operation != "add" && req.Operation != "subtract" {
		writeError(w, http.StatusBadRequest, "operation must be 'add' or 'subtract'", "BAD_REQUEST")
		return
	}

	delta := req.Quantity
	if req.Operation == "subtract" {
		delta = -req.Quantity
	}

	result, err := h.stockSvc.Adjust(id, delta, req.Note)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "coffee not found", "NOT_FOUND")
		return
	}
	if errors.Is(err, domain.ErrInsufficientStock) {
		writeError(w, http.StatusUnprocessableEntity, "not enough stock to subtract", "UNAVAILABLE")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"coffee_id":    id,
		"old_stock":    result.OldStock,
		"result_stock": result.ResultStock,
	})
}

// GET /admin/orders
func (h *AdminHandler) ListOrders(w http.ResponseWriter, r *http.Request) {
	statusFilter := r.URL.Query().Get("status")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	orders, err := h.orderSvc.ListAll(statusFilter, limit, offset)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

// POST /admin/orders/{id}/mark-paid
// Admin marks an order as paid manually (payment is collected outside the
// app, e.g. via Rappi Link PSE). Records payment_provider="manual".
func (h *AdminHandler) MarkPaid(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	order, err := h.orderSvc.MarkPaid(id)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order not found", "NOT_FOUND")
		return
	}
	if errors.Is(err, domain.ErrPaymentAlreadyPaid) {
		writeError(w, http.StatusConflict, "order is already paid", "PAYMENT_ALREADY_PAID")
		return
	}
	if errors.Is(err, domain.ErrPaymentUnavailable) {
		writeError(w, http.StatusUnprocessableEntity, "order cannot be paid in its current state", "PAYMENT_UNAVAILABLE")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

// POST /admin/orders/{id}/cancel
// Admin cancels an order: stock is restored atomically. Works even on paid
// orders — the refund is handled outside the app by the admin.
func (h *AdminHandler) CancelOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	order, err := h.orderSvc.CancelAdmin(id)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order not found", "NOT_FOUND")
		return
	}
	if errors.Is(err, domain.ErrOrderNotCancellable) {
		writeError(w, http.StatusUnprocessableEntity, "order cannot be cancelled in its current status", "NOT_CANCELLABLE")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

// PATCH /admin/orders/{id}/status
func (h *AdminHandler) UpdateOrderStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req struct {
		Status         string  `json:"status"`
		TrackingNumber *string `json:"tracking_number,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Status == "" {
		writeError(w, http.StatusBadRequest, "status is required", "BAD_REQUEST")
		return
	}

	order, err := h.orderSvc.UpdateStatus(id, domain.OrderStatus(req.Status), req.TrackingNumber)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order not found", "NOT_FOUND")
		return
	}
	if errors.Is(err, domain.ErrPaymentRequired) {
		writeError(w, http.StatusUnprocessableEntity, "order must be paid before processing", "PAYMENT_REQUIRED")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

// GET /admin/coffees — catálogo completo (incluye archivados) para el panel.
func (h *AdminHandler) ListCoffees(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	coffees, err := h.coffeeSvc.List(store.CoffeeFilters{
		IncludeArchived: true,
		Page:            page,
		Limit:           limit,
	})
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, coffees)
}

// PATCH /admin/coffees/{id}/archive — archiva o desarchiva el café
// (archivado desaparece del catálogo público pero conserva su historial).
func (h *AdminHandler) ArchiveCoffee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Archived bool `json:"archived"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body", "BAD_REQUEST")
		return
	}
	c, err := h.coffeeSvc.SetArchived(id, req.Archived)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "coffee not found", "NOT_FOUND")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// DELETE /admin/orders/{id} — hard-delete de una orden (order_items cae por
// CASCADE). Herramienta de limpieza del panel para datos de prueba; el
// registro externo de la pasarela no se toca.
func (h *AdminHandler) DeleteOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.orderSvc.DeleteAdminOrder(id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "order not found", "NOT_FOUND")
			return
		}
		writeInternalError(w, err)
		return
	}
	log.Printf("ADMIN order deleted: %s", id)
	w.WriteHeader(http.StatusNoContent)
}
