package entities

import "time"

// Category represents an event category (e.g. Music, Sports, Comedy).
type Category struct {
	ID           string    `db:"id"            json:"id"`
	Name         string    `db:"name"          json:"name"`
	Slug         string    `db:"slug"          json:"slug"`
	Description  *string   `db:"description"   json:"description"`
	Icon         *string   `db:"icon"          json:"icon"`
	Color        *string   `db:"color"         json:"color"`
	DisplayOrder int       `db:"display_order" json:"display_order"`
	IsActive     bool      `db:"is_active"     json:"is_active"`
	CreatedAt    time.Time `db:"created_at"    json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at"    json:"updated_at"`
}
