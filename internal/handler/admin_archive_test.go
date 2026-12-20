package handler

import (
	"coffeeproyect/internal/cache/memory"
	"coffeeproyect/internal/domain"
	"coffeeproyect/internal/event"
	"coffeeproyect/internal/middleware"
	"coffeeproyect/internal/service"
	"coffeeproyect/internal/store"
	memstore "coffeeproyect/internal/store/memory"
	"encoding/json"
	"net/http"
	"testing"
)

// newAdminMuxFull igual a newAdminMux pero expone los stores y registra las
// rutas nuevas (listado admin de cafés, archivado y borrado de órdenes).
func newAdminMuxFull() (*http.ServeMux, *memstore.CoffeeStore, *memstore.OrderStore) {
	coffeeStore := memstore.NewCoffeeStore()
	stockStore := memstore.NewStockStore()
	orderStore := memstore.NewOrderStore()
	bus := event.NewBus()
	coffeeSvc := service.NewCoffeeService(coffeeStore).WithCache(memory.NewCoffeeCache())
	stockSvc := service.NewStockService(stockStore, coffeeSvc, bus)
	orderSvc := service.NewOrderService(orderStore)
	adminH := NewAdminHandler(stockSvc, orderSvc).WithCoffeeService(coffeeSvc)
	requireAdmin := middleware.RequireAdmin(testAdminKey)

	mux := http.NewServeMux()
	mux.Handle("GET /admin/coffees", requireAdmin(http.HandlerFunc(adminH.ListCoffees)))
	mux.Handle("PATCH /admin/coffees/{id}/archive", requireAdmin(http.HandlerFunc(adminH.ArchiveCoffee)))
	mux.Handle("DELETE /admin/orders/{id}", requireAdmin(http.HandlerFunc(adminH.DeleteOrder)))
	return mux, coffeeStore, orderStore
}

func TestAdmin_ArchiveCoffee_roundTrip(t *testing.T) {
	mux, coffeeStore, _ := newAdminMuxFull()

	c, err := coffeeStore.Create(domain.Coffee{
		Name: "Café de prueba", Process: "lavado", RoastLevel: "medium",
		PriceCents: 1000, BagSizeGrams: 250, Currency: "COP", Available: true,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Archivado: 200 y el café queda marcado.
	rec := adminReq(mux, "PATCH", "/admin/coffees/"+c.ID+"/archive", map[string]bool{"archived": true}, testAdminKey)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var archived domain.Coffee
	if err := json.Unmarshal(rec.Body.Bytes(), &archived); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !archived.Archived {
		t.Fatal("expected archived=true")
	}

	// El listado público lo excluye; el admin lo ve.
	public, _ := coffeeStore.List(store.CoffeeFilters{})
	for _, cf := range public {
		if cf.ID == c.ID {
			t.Fatal("archived coffee must not appear in public list")
		}
	}
	adminList, _ := coffeeStore.List(store.CoffeeFilters{IncludeArchived: true})
	found := false
	for _, cf := range adminList {
		if cf.ID == c.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("archived coffee must appear in admin list")
	}

	rec = adminReq(mux, "GET", "/admin/coffees?limit=50", nil, testAdminKey)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Desarchivado vuelve al público.
	rec = adminReq(mux, "PATCH", "/admin/coffees/"+c.ID+"/archive", map[string]bool{"archived": false}, testAdminKey)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	public, _ = coffeeStore.List(store.CoffeeFilters{})
	found = false
	for _, cf := range public {
		if cf.ID == c.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("unarchived coffee must appear in public list")
	}

	// ID inexistente: 404.
	rec = adminReq(mux, "PATCH", "/admin/coffees/does-not-exist/archive", map[string]bool{"archived": true}, testAdminKey)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestAdmin_DeleteOrder(t *testing.T) {
	mux, _, orderStore := newAdminMuxFull()

	o, err := orderStore.Create(domain.Order{
		UserID:     "u1",
		TotalCents: 1000,
		Currency:   "COP",
		Items:      []domain.OrderItem{{ID: "i1", CoffeeID: "c1", CoffeeName: "Café", Quantity: 1, UnitPriceCents: 1000}},
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	rec := adminReq(mux, "DELETE", "/admin/orders/"+o.ID, nil, testAdminKey)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d (%s)", rec.Code, rec.Body.String())
	}
	if _, err := orderStore.GetByID(o.ID); err != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}

	// Borrar de nuevo: 404.
	rec = adminReq(mux, "DELETE", "/admin/orders/"+o.ID, nil, testAdminKey)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on second delete, got %d", rec.Code)
	}
}

