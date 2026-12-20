package store

import "coffeeproyect/internal/domain"

type CoffeeFilters struct {
	Available  *bool
	RoastLevel string
	Country    string
	Process    string
	Page       int
	Limit      int
	// IncludeArchived trae también los cafés archivados (solo admin).
	IncludeArchived bool
}

type CoffeeStore interface {
	List(filters CoffeeFilters) ([]domain.Coffee, error)
	GetByID(id string) (domain.Coffee, error)
	Create(coffee domain.Coffee) (domain.Coffee, error)
	Update(coffee domain.Coffee) (domain.Coffee, error)
	Delete(id string) error
	// SetArchived marca/desmarca el café como archivado (oculto del frente).
	SetArchived(id string, archived bool) (domain.Coffee, error)
}
