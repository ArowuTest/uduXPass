package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// EventStatsRow holds aggregated order/ticket statistics for a single event.
type EventStatsRow struct {
	EventID     string  `db:"event_id"     json:"event_id"`
	OrderCount  int     `db:"order_count"  json:"order_count"`
	TicketsSold int     `db:"tickets_sold" json:"tickets_sold"`
	Revenue     float64 `db:"revenue"      json:"revenue"`
}

// SalesRow holds daily sales aggregation data.
type SalesRow struct {
	Date         string  `db:"sale_date"     json:"date"`
	OrderCount   int     `db:"order_count"   json:"order_count"`
	TotalRevenue float64 `db:"total_revenue" json:"total_revenue"`
}

// SalesSummary holds aggregate totals for a time window.
type SalesSummary struct {
	TotalOrders  int     `db:"total_orders"  json:"total_orders"`
	TotalRevenue float64 `db:"total_revenue" json:"total_revenue"`
}

// SalesAnalyticsResult is the full result returned by GetSalesAnalytics.
type SalesAnalyticsResult struct {
	Summary    SalesSummary `json:"summary"`
	DailySales []SalesRow   `json:"daily_sales"`
}

// UserSummary holds aggregate user counts plus verification and buyer stats.
type UserSummary struct {
	TotalUsers    int `db:"total_users"           json:"total_users"`
	ActiveUsers   int `db:"active_users"          json:"active_users"`
	NewUsers      int `db:"new_users"             json:"new_users"`
	EmailVerified int `db:"email_verified_count"  json:"email_verified"`
	PhoneVerified int `db:"phone_verified_count"  json:"phone_verified"`
	BuyerCount    int `db:"buyer_count"           json:"buyers"`
}

// ProviderRow holds user count per auth provider.
type ProviderRow struct {
	Provider string `db:"auth_provider" json:"auth_provider"`
	Count    int    `db:"count"         json:"count"`
}

// DailyRegistrationRow holds daily new user registration counts.
type DailyRegistrationRow struct {
	Date  string `db:"reg_date" json:"date"`
	Count int    `db:"count"    json:"count"`
}

// UserAnalyticsResult is the full result returned by GetUserAnalytics.
type UserAnalyticsResult struct {
	Summary            UserSummary            `json:"summary"`
	ProviderBreakdown  []ProviderRow          `json:"auth_provider_breakdown"`
	DailyRegistrations []DailyRegistrationRow `json:"daily_registrations"`
}

// OrderExportRow holds the fields needed for CSV order export.
type OrderExportRow struct {
	ID            string    `db:"id"`
	Code          string    `db:"code"`
	EventID       string    `db:"event_id"`
	UserID        string    `db:"user_id"`
	CustomerEmail string    `db:"customer_email"`
	CustomerPhone string    `db:"customer_phone"`
	TotalAmount   float64   `db:"total_amount"`
	Currency      string    `db:"currency"`
	Status        string    `db:"status"`
	PaymentMethod string    `db:"payment_method"`
	CreatedAt     time.Time `db:"created_at"`
	ExpiresAt     time.Time `db:"expires_at"`
}

// AnalyticsRepository defines the contract for all analytics and reporting queries.
// All implementations must live in infrastructure/database/postgres.
type AnalyticsRepository interface {
	// GetBulkEventStats returns aggregated order/ticket stats for all events.
	// Used to enrich the admin event list without N+1 queries.
	GetBulkEventStats(ctx context.Context) ([]EventStatsRow, error)

	// GetPaidOrderCountForEvent returns the number of paid/completed orders for an event.
	// Used as a guard before deleting a published event.
	GetPaidOrderCountForEvent(ctx context.Context, eventID uuid.UUID) (int, error)

	// GetSalesAnalytics returns daily sales breakdown and summary totals for a time window.
	GetSalesAnalytics(ctx context.Context, start, end time.Time) (*SalesAnalyticsResult, error)

	// GetUserAnalytics returns user registration, provider, and verification analytics.
	GetUserAnalytics(ctx context.Context, start, end time.Time) (*UserAnalyticsResult, error)

	// ExportOrders returns all orders (optionally filtered by eventID) for CSV export.
	// Pass a nil eventID to export all orders.
	ExportOrders(ctx context.Context, eventID *uuid.UUID) ([]OrderExportRow, error)
}
