# uduXPass Non-GCP Hardening Status

This document tracks work that can be completed before the GCP go-live migration.

## Fixed in this pass

- Admin 2FA login now returns structured `TOTP_REQUIRED` and `INVALID_TOTP` responses instead of falling through as generic server errors.
- The frontend API refresh interceptor no longer swallows admin login and 2FA failures by trying to refresh a session during login.
- Admin settings TOTP setup now has backend-compatible endpoint aliases:
  - `POST /v1/admin/auth/totp/setup`
  - `POST /v1/admin/auth/totp/verify`
  - `POST /v1/admin/auth/totp/disable`
- TOTP setup responses now include both canonical backend fields and the frontend compatibility fields expected by the settings page.
- The settings page now merges server settings over safe defaults instead of replacing defaults with an empty or partial object.
- The settings page renders the TOTP QR payload as an actual QR code, rather than treating the `otpauth://` payload as an image URL.
- Upload validation now checks file bytes as well as declared MIME type, reducing spoofed media upload risk.
- Uploaded filenames now use server-approved extensions from validated MIME types.
- Local file deletion now rejects path traversal attempts.
- Local upload serving now respects `UPLOAD_DIR` rather than hard-coded `./uploads`.
- The scanner offline validator now persists locally used tickets, so repeat offline scans on the same device are blocked.
- Removed noisy admin permission debug logging from authentication middleware.

## Still not GCP-dependent, still to do

- Add a durable non-local object storage provider for current hosting if Render remains in use before GCP. Firebase is not recommended just for storage; use an S3-compatible provider, Cloudflare R2, Supabase Storage, or move directly to GCS during GCP cutover.
- Add a real audit log table/service for admin actions, payment status changes, scanner validations, and ticket lifecycle events.
- Enforce admin 2FA by policy after all active admins have enrolled, with a break-glass recovery process.
- Replace JavaScript-readable admin route cookies with a server-issued session or backend-for-frontend pattern.
- Build scanner event preload and sync conflict reporting for real event-day offline mode.
- Add checkout/payment/scanner Playwright tests to CI.
- Add high-concurrency backend tests around order creation, payment confirmation, hold expiry, and scanner redemption.
- Add production-grade metrics and alerts before a paid public launch.

## Storage recommendation before GCP

Do not introduce Firebase as temporary storage unless the product needs Firebase-specific realtime or identity features. For media and ticket assets, keep the existing storage abstraction and either:

1. Move directly to GCP Cloud Storage as part of the GCP go-live work, or
2. Use S3-compatible object storage temporarily, then swap the provider behind the same interface during GCP migration.

