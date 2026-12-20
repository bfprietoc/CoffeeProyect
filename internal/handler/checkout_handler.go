package handler

import (
	"coffeeproyect/internal/auth"
	"coffeeproyect/internal/domain"
	"coffeeproyect/internal/service"
	"encoding/json"
	"errors"
	"net/http"
)

type CheckoutHandler struct {
	svc *service.CheckoutService
}

func NewCheckoutHandler(svc *service.CheckoutService) *CheckoutHandler {
	return &CheckoutHandler{svc: svc}
}

func (h *CheckoutHandler) Validate(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "UNAUTHORIZED")
		return
	}

	result, err := h.svc.Validate(userID)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *CheckoutHandler) PlaceOrder(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "UNAUTHORIZED")
		return
	}

	var req struct {
		AddressID      string `json:"address_id"`
		PaymentChannel string `json:"payment_channel"`
		GrindNote      string `json:"grind_note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AddressID == "" {
		writeError(w, http.StatusBadRequest, "address_id is required", "BAD_REQUEST")
		return
	}

	channel := domain.PaymentChannelDefault
	if req.PaymentChannel != "" {
		ch := domain.PaymentChannel(req.PaymentChannel)
		if !domain.ValidPaymentChannel(ch) {
			writeError(w, http.StatusBadRequest, "invalid payment_channel", "BAD_REQUEST")
			return
		}
		channel = ch
	}

	order, err := h.svc.PlaceOrder(userID, req.AddressID, channel, req.GrindNote)
	if errors.Is(err, domain.ErrGrindNoteTooLong) {
		writeError(w, http.StatusBadRequest, "grind_note exceeds 200 characters", "BAD_REQUEST")
		return
	}
	if errors.Is(err, domain.ErrCartEmpty) {
		writeError(w, http.StatusUnprocessableEntity, "cart is empty", "BAD_REQUEST")
		return
	}
	if errors.Is(err, domain.ErrInsufficientStock) {
		writeError(w, http.StatusUnprocessableEntity, "one or more items are out of stock", "UNAVAILABLE")
		return
	}
	if errors.Is(err, domain.ErrCoffeeArchived) {
		writeError(w, http.StatusConflict, "one or more items are archived", "CONFLICT")
		return
	}
	if errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "address not found", "NOT_FOUND")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, order)
}
