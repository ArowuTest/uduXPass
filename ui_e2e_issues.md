# UI E2E Test Issues Catalogue

## Phase 1 — Admin Infrastructure

### Issue 1.2: Events List shows "No events found" in Playwright
- **Root cause**: `AdminEventsPage.tsx` falls back to hardcoded `mockEvents` array when API call fails. The API call uses `localStorage.getItem('adminToken')` but in a fresh Playwright context the token key may differ from what the login flow stores. The mock events array contains "Davido Live in Lagos" etc, not the real DB events — so the Playwright content check for "E2E Lagos Music Festival" fails.
- **Fix**: Remove mock data fallback entirely. Always use real API data. If API fails, show error state not fake data.

### Issue 1.3: Event Detail View redirects to /admin/dashboard
- **Root cause**: The `AdminEventsPage` View button navigates to `/admin/events/:id` but the event object from mock data has a different ID format than the real DB UUID. The route guard redirects to dashboard when the event isn't found.
- **Fix**: Resolved by fixing Issue 1.2 (real data will have correct UUIDs).

### Issue 4.3/4.4/4.5: Analytics/Users/Settings nav links time out in Phase 4
- **Root cause**: After navigating through Orders → Tickets, the admin sidebar nav links for Analytics/Users/Settings are `<Link>` elements inside the sidebar. When the sidebar is in collapsed state (`isSidebarOpen=false`), the `<span>` text is hidden (`{isSidebarOpen && <span>{item.title}</span>}`), so `a:has-text("Analytics")` finds no visible element. The Playwright locator times out.
- **Fix**: The sidebar starts open (`useState(true)`) so this should work. The issue is that after clicking Orders and Tickets, the sidebar may have been collapsed by a mobile breakpoint or a previous interaction. Fix: use `data-testid` attributes on nav links, or use the `href` attribute selector instead of text.

## Phase 2 — User Account & Purchase Flow

### Issue 2.2: Browse Events nav link not clickable
- **Root cause**: The Navbar has `<div className="hidden md:flex">` for desktop nav links. The Playwright viewport is set to 390×844 (mobile), so the desktop nav links are hidden with CSS `display:none`. The locator resolves the element but it's not visible.
- **Fix**: Use a wider viewport (1280×800) for user portal tests, OR click the mobile hamburger menu first, OR navigate directly to `/events`.

## Phase 3 — Gate Validation

### Issue 3.1: Scanner login page — input[type="email"] not found
- **Root cause**: The scanner PWA login page may use a different input structure (e.g., `id="email"` or a custom component). The `input[type="email"]` selector doesn't match.
- **Fix**: Use more flexible selectors: `input[name="email"]`, `input[placeholder*="email" i]`, or `#email`.

### Issue 3.3: Start Session button disabled
- **Root cause**: After the scanner login failed (3.1), the page is still on the Login page. The "Start" button found is actually the disabled submit button on the Login page. The scanner is not actually logged in.
- **Fix**: Fix 3.1 first (correct login selectors), then 3.3 will resolve.

### Issue 3.6: DB insert fails — column "payment_status" does not exist
- **Root cause**: The orders table does not have a `payment_status` column. The correct columns are `status` (order_status enum) and `paid_at` (timestamp).
- **Fix**: Remove `payment_status` from INSERT. Use `status='completed'` and set `paid_at=now()`. Also need to add required `code`, `email`, `expires_at`, `secret` columns.

## Summary of Fixes Needed

| # | File | Fix |
|---|---|---|
| 1 | `AdminEventsPage.tsx` | Remove mock data fallback, always use real API |
| 2 | `AdminEventsPage.tsx` | Add `data-testid` to event cards for reliable Playwright selection |
| 3 | `AdminLayout.tsx` | Add `data-testid` to nav links |
| 4 | `ui_e2e_full.py` | Use wider viewport for user portal, navigate directly to /events |
| 5 | `ui_e2e_full.py` | Fix scanner login selectors |
| 6 | `ui_e2e_full.py` | Fix DB INSERT for orders (correct columns) |
| 7 | `ui_e2e_full.py` | Use `data-testid` or `href` selectors for admin nav in Phase 4 |
