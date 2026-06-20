package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type analyticsRepository struct {
	db *sqlx.DB
}

// NewAnalyticsRepository creates a new AnalyticsRepository backed by PostgreSQL.
func NewAnalyticsRepository(db *sqlx.DB) repositories.AnalyticsRepository {
	return &analyticsRepository{db: db}
}

// GetBulkEventStats returns aggregated order/ticket stats for all events in a single query.
func (r *analyticsRepository) GetBulkEventStats(ctx context.Context) ([]repositories.EventStatsRow, error) {
	query := `
		SELECT
			o.event_id::text AS event_id,
			COUNT(DISTINCT o.id)                                          AS order_count,
			COUNT(t.id)                                                   AS tickets_sold,
			COALESCE(SUM(CASE WHEN o.status::text IN ('paid','confirmed','completed') THEN o.total_amount ELSE 0 END), 0) AS revenue
		FROM orders o
		LEFT JOIN order_lines ol ON ol.order_id = o.id
		LEFT JOIN tickets t      ON t.order_line_id = ol.id
		WHERE o.is_active = true
		GROUP BY o.event_id`
	var rows []repositories.EventStatsRow
	if err := r.db.SelectContext(ctx, &rows, query); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetBulkEventStats: %w", err)
	}
	if rows == nil {
		rows = []repositories.EventStatsRow{}
	}
	return rows, nil
}

// GetPaidOrderCountForEvent returns the count of paid/completed orders for a given event.
func (r *analyticsRepository) GetPaidOrderCountForEvent(ctx context.Context, eventID uuid.UUID) (int, error) {
	var count int
	query := `SELECT COUNT(*) FROM orders WHERE event_id = $1 AND status::text IN ('paid', 'confirmed', 'completed')`
	if err := r.db.GetContext(ctx, &count, query, eventID); err != nil {
		return 0, fmt.Errorf("analyticsRepository.GetPaidOrderCountForEvent: %w", err)
	}
	return count, nil
}

// GetSalesAnalytics returns daily sales breakdown and summary totals for a time window.
func (r *analyticsRepository) GetSalesAnalytics(ctx context.Context, start, end time.Time) (*repositories.SalesAnalyticsResult, error) {
	// Daily breakdown
	dailyQuery := `
		SELECT
			TO_CHAR(DATE(created_at), 'YYYY-MM-DD') AS sale_date,
			COUNT(*)                                 AS order_count,
			COALESCE(SUM(total_amount), 0)           AS total_revenue
		FROM orders
		WHERE status::text IN ('paid', 'confirmed', 'completed')
			AND created_at >= $1
			AND created_at <= $2
		GROUP BY DATE(created_at)
		ORDER BY sale_date ASC`
	var dailySales []repositories.SalesRow
	if err := r.db.SelectContext(ctx, &dailySales, dailyQuery, start, end); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetSalesAnalytics daily: %w", err)
	}
	if dailySales == nil {
		dailySales = []repositories.SalesRow{}
	}

	// Summary totals
	summaryQuery := `
		SELECT
			COUNT(*)                       AS total_orders,
			COALESCE(SUM(total_amount), 0) AS total_revenue
		FROM orders
		WHERE status::text IN ('paid', 'confirmed', 'completed')
			AND created_at >= $1
			AND created_at <= $2`
	var summary repositories.SalesSummary
	if err := r.db.GetContext(ctx, &summary, summaryQuery, start, end); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetSalesAnalytics summary: %w", err)
	}

	return &repositories.SalesAnalyticsResult{
		Summary:    summary,
		DailySales: dailySales,
	}, nil
}

// GetUserAnalytics returns user registration, provider, and verification analytics.
func (r *analyticsRepository) GetUserAnalytics(ctx context.Context, start, end time.Time) (*repositories.UserAnalyticsResult, error) {
	// Summary counts — includes verification and buyer stats in a single query via a subquery.
	var summary repositories.UserSummary
	if err := r.db.GetContext(ctx, &summary, `
		SELECT
			COUNT(*)                                                                AS total_users,
			COUNT(*) FILTER (WHERE is_active = true)                                AS active_users,
			COUNT(*) FILTER (WHERE created_at >= $1 AND created_at <= $2)           AS new_users,
			COUNT(*) FILTER (WHERE email_verified = true)                           AS email_verified_count,
			COUNT(*) FILTER (WHERE phone_verified = true)                           AS phone_verified_count,
			(SELECT COUNT(DISTINCT user_id) FROM orders
			 WHERE status::text IN ('paid','confirmed','completed') AND user_id IS NOT NULL) AS buyer_count
		FROM users`, start, end); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetUserAnalytics summary: %w", err)
	}

	// Auth provider breakdown
	var providerBreakdown []repositories.ProviderRow
	if err := r.db.SelectContext(ctx, &providerBreakdown, `
		SELECT auth_provider, COUNT(*) AS count
		FROM users
		GROUP BY auth_provider
		ORDER BY count DESC`); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetUserAnalytics providers: %w", err)
	}
	if providerBreakdown == nil {
		providerBreakdown = []repositories.ProviderRow{}
	}

	// Daily registrations
	var dailyRegistrations []repositories.DailyRegistrationRow
	if err := r.db.SelectContext(ctx, &dailyRegistrations, `
		SELECT
			TO_CHAR(DATE(created_at), 'YYYY-MM-DD') AS reg_date,
			COUNT(*) AS count
		FROM users
		WHERE created_at >= $1 AND created_at <= $2
		GROUP BY DATE(created_at)
		ORDER BY reg_date ASC`, start, end); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetUserAnalytics daily: %w", err)
	}
	if dailyRegistrations == nil {
		dailyRegistrations = []repositories.DailyRegistrationRow{}
	}

	return &repositories.UserAnalyticsResult{
		Summary:            summary,
		ProviderBreakdown:  providerBreakdown,
		DailyRegistrations: dailyRegistrations,
	}, nil
}

// ExportOrders returns all orders (optionally filtered by eventID) for CSV export.
func (r *analyticsRepository) ExportOrders(ctx context.Context, eventID *uuid.UUID) ([]repositories.OrderExportRow, error) {
	query := `
		SELECT o.id::text, o.code, o.event_id::text,
		       COALESCE(o.user_id::text,'')        AS user_id,
		       COALESCE(o.customer_email,'')        AS customer_email,
		       COALESCE(o.customer_phone,'')        AS customer_phone,
		       o.total_amount, o.currency, o.status,
		       COALESCE(o.payment_method::text,'')  AS payment_method,
		       o.created_at, o.expires_at
		FROM orders o
		WHERE o.is_active = true`
	args := []interface{}{}
	if eventID != nil {
		query += " AND o.event_id = $1"
		args = append(args, *eventID)
	}
	query += " ORDER BY o.created_at DESC LIMIT 10000"

	var rows []repositories.OrderExportRow
	if err := r.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, fmt.Errorf("analyticsRepository.ExportOrders: %w", err)
	}
	if rows == nil {
		rows = []repositories.OrderExportRow{}
	}
	return rows, nil
}

// GetDashboardStats returns all admin dashboard summary metrics in a single DB round-trip.
// Replaces the 21-query N+1 pattern that was previously in GetDashboard.
func (r *analyticsRepository) GetDashboardStats(ctx context.Context) (*repositories.DashboardStats, error) {
	query := `
		SELECT
			(SELECT COUNT(*) FROM events WHERE is_active = true)                                           AS total_events,
			(SELECT COUNT(*) FROM events WHERE is_active = true AND status::text IN ('published','on_sale')) AS active_events,
			(SELECT COUNT(*) FROM orders WHERE is_active = true)                                           AS total_orders,
			(SELECT COUNT(*) FROM orders WHERE is_active = true AND status = 'paid')                       AS paid_orders,
			(SELECT COALESCE(SUM(total_amount), 0) FROM orders WHERE is_active = true AND status = 'paid') AS total_revenue,
			(SELECT COUNT(*) FROM orders
			 WHERE is_active = true AND status = 'paid'
			   AND created_at >= DATE_TRUNC('month', NOW()))                                               AS orders_this_month,
			(SELECT COALESCE(SUM(total_amount), 0) FROM orders
			 WHERE is_active = true AND status = 'paid'
			   AND created_at >= DATE_TRUNC('month', NOW()))                                               AS revenue_this_month,
			(SELECT COALESCE(SUM(sold), 0) FROM ticket_tiers WHERE is_active = true)                       AS total_tickets_sold,
			(SELECT COUNT(*) FROM tickets WHERE status = 'redeemed')                                       AS total_tickets_scanned`
	var stats repositories.DashboardStats
	if err := r.db.GetContext(ctx, &stats, query); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetDashboardStats: %w", err)
	}
	return &stats, nil
}

// GetTopEvents returns the top N events by tickets sold for the dashboard.
func (r *analyticsRepository) GetTopEvents(ctx context.Context, limit int) ([]repositories.TopEventRow, error) {
	query := `
		SELECT
			e.id::text                                                          AS event_id,
			e.name,
			TO_CHAR(e.event_date, 'YYYY-MM-DD')                                AS event_date,
			e.venue_city,
			e.status::text                                                      AS status,
			COALESCE(tt_agg.tickets_sold, 0)                                   AS tickets_sold,
			COALESCE(o_agg.revenue, 0)                                         AS revenue
		FROM events e
		LEFT JOIN (
			SELECT event_id, COALESCE(SUM(sold), 0) AS tickets_sold
			FROM ticket_tiers
			WHERE is_active = true
			GROUP BY event_id
		) tt_agg ON tt_agg.event_id = e.id
		LEFT JOIN (
			SELECT event_id, COALESCE(SUM(total_amount), 0) AS revenue
			FROM orders
			WHERE is_active = true AND status = 'paid'
			GROUP BY event_id
		) o_agg ON o_agg.event_id = e.id
		WHERE e.is_active = true
		ORDER BY tickets_sold DESC
		LIMIT $1`
	var rows []repositories.TopEventRow
	if err := r.db.SelectContext(ctx, &rows, query, limit); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetTopEvents: %w", err)
	}
	if rows == nil {
		rows = []repositories.TopEventRow{}
	}
	return rows, nil
}

// GetRecentOrders returns the most recent paid orders for the dashboard.
func (r *analyticsRepository) GetRecentOrders(ctx context.Context, limit int) ([]repositories.RecentOrderRow, error) {
	query := `
		SELECT
			id::text,
			code,
			customer_email,
			total_amount,
			currency,
			status::text AS status,
			TO_CHAR(created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"') AS created_at
		FROM orders
		WHERE is_active = true AND status = 'paid'
		ORDER BY created_at DESC
		LIMIT $1`
	var rows []repositories.RecentOrderRow
	if err := r.db.SelectContext(ctx, &rows, query, limit); err != nil {
		return nil, fmt.Errorf("analyticsRepository.GetRecentOrders: %w", err)
	}
	if rows == nil {
		rows = []repositories.RecentOrderRow{}
	}
	return rows, nil
}
