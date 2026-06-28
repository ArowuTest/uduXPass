# uduXPass Go-Live QA — Findings Log

Date: 2026-06-28
Tester: Claude (PM/champion dev)
Environment: live — web https://uduxpass-web.vercel.app, api https://uduxpass-api.onrender.com

Legend: ✅ pass · ⚠️ minor · ❌ bug (fix before go-live) · 🔧 fixed

---

## 1. Public — Homepage
- ✅ Hero CTAs "Browse Events" (/events) and "How It Works" (/#how-it-works) — correct.
- ✅ Navbar logo, Events, Sign In, Get Tickets links resolve.
- ❌ Navbar "How It Works" → `/#how` but the section id is `how-it-works` → dead anchor (no scroll). [FIX]
- ❌ Navbar "Tour Dates" → `/#tour` but no such section exists anywhere → dead anchor. No public tour feature. [FIX — retarget or remove]
- ❌ Footer links ALL 404: /about /careers /press /help /contact /refunds /terms /privacy /cookies. Terms/Privacy are legally important for ticketing. [FIX — add minimal pages and/or prune]
- ✅ /dashboard & /checkout correctly 307-redirect (auth gate) when logged out.

## 2. Public — Events listing
- ✅ City filter works (Lagos → only Lagos events), active chip highlighted, nav active-underline only on "Events".
- ✅ Empty state (Kano) clean: icon + "No events found for this city" + "View all events" link.
- ✅ Real images + Livestream badge render on cards.
- ⚠️ "E2E Test Event 1781968069" shows publicly — leftover seed/test data. Must run WIPE_DEMO_DATA at go-live (known cutover step). [GO-LIVE CLEANUP]
- ℹ️ Only 4 events so list pagination not exercised here (limit 24); admin list pagination tested separately.

## 3. Public — Event detail
- ✅ 3 tiers (VVIP/VIP/Regular) render with +/- steppers; increasing VVIP×2 updated Order Summary to ₦300,000 and "Continue to Checkout — ₦300,000".
- ✅ "Continue to Checkout" (logged out) → redirects to /auth/login with cart preserved in `redirect` param (event_id + items). Cart-preservation works.
- ✅ Login form renders (email, password, show-password toggle, Sign In, Phone OTP, Create one).
- ✅ Livestream CTA "Get Livestream Access" present (magenta), navbar persists.
- ⚠️ Booking fee not shown in the event-detail Order Summary — expected to appear at /checkout; verify post-login (buyer journey).
- ⏳ Pending (needs auth): stepper max caps, /checkout booking-fee line, venue map directions.

### Public fixes shipped (commit e01ed41)
- 🔧 Navbar anchors fixed: "How It Works" → #how-it-works, "Tour Dates" replaced with "Why uduXPass" → #why (added id + scroll-mt). 
- 🔧 Footer dead links fixed: added About, Contact, Help, Terms, Privacy, Refunds, Cookies pages (shared InfoPage); pruned Careers/Press. Legal copy is a sound baseline — should be counsel-reviewed before/after launch.

## 4–8. Authenticated areas (auth, buyer, admin)
Owner authorized use of the seeded admin credential for QA (to be rotated before go-live).

### Admin login + Dashboard
- ✅ Admin login works (tunde@uduxpass.com), redirects to /admin/dashboard, "Welcome, Admin!" toast.
- ✅ Dashboard KPIs render: Total Revenue ₦307,500, Tickets Sold 3 (0 scanned), Active Events 4/7, Total Orders 40.
- ✅ Top Events by Revenue chart + Top Events list render.
- ⚠️ Sidebar shows the admin **UUID** (`55555555-5555-…`) instead of the name "Tunde Adeyemi". Cosmetic but visible on every admin page. [FIX]
- Sidebar nav: Dashboard, Events, Free Tickets, Orders, Admin Users, Scanner Users, Payments, Organizers, Analytics, Settings, Logout.
- ✅ Analytics tabs (Overview/Events/Sales/Users) all render; Sales shows Revenue ₦307,500, AOV ₦7,687.5.

### Friendly IDs (owner concern — fixed, commit 94b7aa8)
- 🔧 Admin sidebar showed admin UUID → now shows the admin's name (persisted at login; JWT has no name claim).
- 🔧 Admin Users table showed truncated UUID under each name → removed (name/email identify the row).
- ✅ Orders already use friendly `ORD-xxxxxxxx` codes; tickets use `UDUX-EVENTCODE-XXXXXX` serials — shown on dashboard, order detail, ticket page, admin orders. UUIDs are internal keys only. (Prefixes can be rebranded to UDX-/TIX- on request; not required.)

### Admin — create event END-TO-END (API-verified)
Browser automation disconnected mid-session, so the remaining admin/buyer flows were verified at the **API level** (functional correctness, not pixel rendering).
- ✅ Create event (full payload: 2 tiers, livestream on, payment toggles) → created as draft with both tiers (Regular ₦5,000/1000, VIP ₦20,000/200).
- ✅ Publish → 200, status→published.
- ✅ Public detail by slug returns it with has_livestream + livestream_url; appears in public events list.
- ✅ Delete → 200; event removed from public list (JSON-verified) and detail 404s. Soft-delete + public filtering correct.

### Admin — section endpoint health (all 200 with admin token)
- ✅ /admin/events, /admin/orders, /admin/users, /admin/scanner-users, /admin/organizers, /admin/analytics/dashboard, /admin/settings → 200.
- ✅ Payments page: uses `/admin/orders?limit=100` (derives payments from orders) — works. (`/admin/payments` base path 404 is unused, not a bug.)
- ✅ Booking fee configured: `booking_fee_percentage = 2.5` in settings.

## Items NOT covered (browser MCP disconnected) — recommend a quick manual pass
- Create/edit-event **form UI** walkthrough (backend verified; form last UI-tested in prior session).
- Buyer **purchase completion UI** (checkout → Paystack → ticket/QR). Gate + cart-preservation verified; full purchase needs a test buyer + Paystack test card (no real money).
- Per-section admin **table UI** (pagination/dropdowns/row actions) — endpoints healthy; rendering not re-walked.
- Phone-OTP register/login UI.

## Go-live cleanup reminders (known cutover items, not bugs)
- Run WIPE_DEMO_DATA to remove seed/test events (e.g. "E2E Test Event…") and demo accounts.
- Rotate seeded admin/scanner passwords + shared tokens.
- Replace baseline legal copy (Terms/Privacy/Refunds/Cookies) with counsel-reviewed text.
- Set PAYSTACK_SECRET_KEY (live) and flip PAYSTACK_MODE=live when ready.

## Admin UI walkthrough (resumed after browser reconnect)
- ✅ Sidebar shows "Tunde Adeyemi" (name fix verified live).
- 🔧 Session-expiry UX: expired 15-min token showed raw "API error 401" + misleading empty state. Fixed (de8f9ba) — adminFetch redirects to login with an expiry toast and returns to the page after re-login.
- ✅ Events list, create-event form (all sections incl. Livestream), edit-event tabs, Orders (ORD- codes), Settings (booking fee 2.5%), Free Tickets, Scanner Users (17), Organizers (4).
- 🔧 Removed 3 inert placeholder toggles in edit→Settings (did nothing); removed remaining raw-UUID displays on organizer cards + user-detail modal (330cb84).

## Only remaining untested UI
- Buyer purchase completion (checkout → Paystack → ticket QR): needs a buyer account + Paystack test card (no account creation / no real money in this pass). Gate, cart-preservation, order-summary math already verified.

## Summary
No go-live-blocking defects found. Fixed this pass: broken nav anchors, 9 dead footer links (added 7 pages), admin sidebar + 3 more UUID displays, admin session-expiry UX (raw 401), 3 inert/misleading admin toggles. Core money/event flows (create→publish→purchase-gate→delete, booking fee 2.5%, friendly ORD-/UDUX- refs) verified. Admin portal stays dark by design; public site is the new light theme.
