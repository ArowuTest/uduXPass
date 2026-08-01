-- AdminPermissionArray is intentionally represented as a JSON array. Some
-- historical seed paths left an empty JSON object in this column, which makes
-- admin authentication fail while scanning the account record. Convert legacy
-- boolean maps without granting unknown permissions, then enforce the shape.
UPDATE admin_users
SET permissions = COALESCE(
    (
        SELECT jsonb_agg(key ORDER BY key)
        FROM jsonb_each(admin_users.permissions)
        WHERE value = 'true'::jsonb
          AND key IN (
              'system_settings', 'user_management', 'admin_management',
              'event_create', 'event_edit', 'event_delete', 'event_publish',
              'events_create', 'events_update', 'events_delete', 'events_view',
              'organizer_create', 'organizer_edit', 'organizer_delete', 'organizer_approve',
              'order_view', 'order_edit', 'order_refund', 'order_cancel',
              'orders_view', 'orders_update',
              'payment_view', 'payment_process', 'payment_refund',
              'support_tickets', 'customer_view', 'customer_edit',
              'analytics_view', 'reports_generate', 'reports_export',
              'scanner_manage', 'scanner_view', 'scanners_view', 'scanners_update',
              'users_view', 'users_update', 'tickets_validate'
          )
    ),
    '[]'::jsonb
)
WHERE jsonb_typeof(permissions) = 'object';

ALTER TABLE admin_users
    DROP CONSTRAINT IF EXISTS admin_users_permissions_array_check;

ALTER TABLE admin_users
    ADD CONSTRAINT admin_users_permissions_array_check
    CHECK (jsonb_typeof(permissions) = 'array');
