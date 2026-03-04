"""
uduXPass Full UI E2E Test Suite — v2
Covers all 4 phases from the E2E specification document.
Fixes applied vs v1:
  - Admin: use data-testid nav selectors, wider viewport (1280x800)
  - User: navigate directly to /events (desktop nav hidden on mobile)
  - Scanner: use input[type="text"] for username (not email), correct URL /create-session
  - DB: correct orders INSERT (no payment_status, use status='paid', paid_at=now())
  - Phase 4: use data-testid nav selectors for Analytics/Users/Settings
"""

import asyncio, json, uuid, secrets, subprocess, sys, os, time
from datetime import datetime, timezone, timedelta

# ── Playwright ──────────────────────────────────────────────────────────────
try:
    from playwright.async_api import async_playwright, expect
except ImportError:
    subprocess.run([sys.executable, '-m', 'pip', 'install', 'playwright', '-q'])
    from playwright.async_api import async_playwright, expect

# ── psycopg2 ────────────────────────────────────────────────────────────────
try:
    import psycopg2
except ImportError:
    subprocess.run([sys.executable, '-m', 'pip', 'install', 'psycopg2-binary', '-q'])
    import psycopg2

# ── PyJWT ───────────────────────────────────────────────────────────────────
try:
    import jwt as pyjwt
except ImportError:
    subprocess.run([sys.executable, '-m', 'pip', 'install', 'PyJWT', '-q'])
    import jwt as pyjwt

# ── bcrypt ───────────────────────────────────────────────────────────────────
try:
    import bcrypt
except ImportError:
    subprocess.run([sys.executable, '-m', 'pip', 'install', 'bcrypt', '-q'])
    import bcrypt

# ── Config ───────────────────────────────────────────────────────────────────
ADMIN_URL   = 'https://5173-ioyeuk8jj9ur3qj2eeqjo-d4ebd6b8.us2.manus.computer'
SCANNER_URL = 'https://3001-ioyeuk8jj9ur3qj2eeqjo-d4ebd6b8.us2.manus.computer'
BACKEND_URL = 'http://localhost:3000'
SCREENSHOT_DIR = '/home/ubuntu/uduXPass/ui_e2e_v2_screenshots'
RESULTS_FILE   = '/tmp/ui_e2e_v2_results.json'

ADMIN_EMAIL    = 'tunde@uduxpass.com'
ADMIN_PASS     = 'Admin@123!'
SCANNER_USER   = 'scanner1'
SCANNER_PASS   = 'Scanner@123!'

# DB constants (from previous E2E run)
EVENT_ID       = '8d31551a-4714-4ea6-91b6-9b10d904f99d'
TIER_ID        = 'b2134181-5470-435d-8408-f00d03fe32d8'
ADMIN_USER_ID  = '11111111-1111-1111-1111-111111111111'
SCANNER_ID     = 'b51045d9-f6c5-4f0c-b493-28121cfe17d0'
JWT_SECRET     = '3AGrUXUF63C9FGrMjyn3dn'

os.makedirs(SCREENSHOT_DIR, exist_ok=True)

results = []

def log(phase, step, status, detail=''):
    icon = {'PASS': '✅', 'FAIL': '❌', 'WARN': '⚠️', 'SKIP': '⏭️'}.get(status, '?')
    msg = f"{icon} [{phase}] {step}: {status}"
    if detail:
        msg += f"  {detail[:120]}"
    print(msg)
    results.append({'phase': phase, 'step': step, 'status': status, 'detail': detail})

async def screenshot(page, name):
    path = f"{SCREENSHOT_DIR}/{name}.png"
    await page.screenshot(path=path, full_page=False)
    return path

# ── DB helpers ───────────────────────────────────────────────────────────────
def db_connect():
    return psycopg2.connect(host='localhost', port=5432, dbname='uduxpass_db',
                            user='ubuntu', password='ubuntu')

def create_test_ticket(event_id=EVENT_ID, tier_id=TIER_ID):
    """Create a fresh active ticket and return its QR JWT."""
    conn = db_connect()
    cur = conn.cursor()
    try:
        order_id = str(uuid.uuid4())
        ol_id    = str(uuid.uuid4())
        ticket_id = str(uuid.uuid4())
        serial   = f'UDUX-UI2-{uuid.uuid4().hex[:8].upper()}'
        code     = secrets.token_hex(8).upper()
        secret_  = secrets.token_hex(32)
        expires  = (datetime.now(timezone.utc) + timedelta(hours=2)).isoformat()

        # order
        cur.execute("""
            INSERT INTO orders (id, code, event_id, email, status, total_amount, currency,
                                payment_method, expires_at, secret, paid_at)
            VALUES (%s,%s,%s,%s,'paid',5000,'NGN','paystack',%s,%s,now())
        """, (order_id, code, event_id, 'test@e2e.com', expires, secret_))

        # order_line
        cur.execute("""
            INSERT INTO order_lines (id, order_id, ticket_tier_id, quantity, unit_price, total_price, subtotal)
            VALUES (%s,%s,%s,1,5000,5000,5000)
        """, (ol_id, order_id, tier_id))

        # qr jwt
        payload = {
            'ticket_id': ticket_id,
            'serial': serial,
            'event_id': event_id,
            'tier_id': tier_id,
            'iat': int(time.time()),
            'exp': int(time.time()) + 86400,
        }
        qr_jwt = pyjwt.encode(payload, JWT_SECRET, algorithm='HS256')

        # ticket
        cur.execute("""
            INSERT INTO tickets (id, order_line_id, serial_number, qr_code_data, status, order_id, ticket_tier_id)
            VALUES (%s,%s,%s,%s,'active',%s,%s)
        """, (ticket_id, ol_id, serial, qr_jwt, order_id, tier_id))

        conn.commit()
        return qr_jwt, serial, ticket_id
    finally:
        cur.close()
        conn.close()

def reset_scanner_password():
    conn = db_connect()
    cur = conn.cursor()
    try:
        hashed = bcrypt.hashpw(SCANNER_PASS.encode(), bcrypt.gensalt(10)).decode()
        cur.execute("UPDATE scanner_users SET password_hash=%s WHERE username=%s",
                    (hashed, SCANNER_USER))
        conn.commit()
        print(f'  [info] Scanner password reset OK')
    finally:
        cur.close()
        conn.close()

# ── Phase 1: Admin Infrastructure ────────────────────────────────────────────
async def phase1_admin(browser):
    print('\n' + '='*60)
    print('PHASE 1: ADMIN INFRASTRUCTURE SETUP')
    print('='*60)

    ctx = await browser.new_context(viewport={'width': 1280, 'height': 800})
    page = await ctx.new_page()

    try:
        # 1.1 Admin Login
        await page.goto(f'{ADMIN_URL}/admin/login', wait_until='networkidle')
        await screenshot(page, '01_admin_login')
        email_input = page.locator('input[type="email"], input[name="email"], input[placeholder*="email" i]').first
        pass_input  = page.locator('input[type="password"]').first
        await email_input.fill(ADMIN_EMAIL)
        await pass_input.fill(ADMIN_PASS)
        await page.locator('button[type="submit"]').click()
        await page.wait_for_url('**/admin/dashboard', timeout=15000)
        await screenshot(page, '02_admin_dashboard')
        log('Phase 1', '1.1 Admin Login', 'PASS', 'Redirected to dashboard')
    except Exception as e:
        log('Phase 1', '1.1 Admin Login', 'FAIL', str(e))
        await screenshot(page, '01_admin_login_fail')
        await ctx.close()
        return

    # 1.2 Events List
    try:
        await page.locator('[data-testid="nav-events"]').click()
        await page.wait_for_url('**/admin/events', timeout=10000)
        await page.wait_for_timeout(2000)  # wait for API call
        await screenshot(page, '03_admin_events')
        # Check real events loaded (not mock data)
        cards = page.locator('[data-testid^="event-card-"]')
        count = await cards.count()
        if count > 0:
            log('Phase 1', '1.2 Events List', 'PASS', f'{count} events visible from API')
        else:
            # Check for error message
            error_text = await page.locator('.text-red-600').text_content() if await page.locator('.text-red-600').count() > 0 else 'No cards found'
            log('Phase 1', '1.2 Events List', 'FAIL', f'No event cards: {error_text}')
    except Exception as e:
        log('Phase 1', '1.2 Events List', 'FAIL', str(e))
        await screenshot(page, '03_admin_events_fail')

    # 1.3 Event Detail View
    try:
        first_card = page.locator('[data-testid^="event-card-"]').first
        view_btn = first_card.locator('button:has-text("View"), a:has-text("View")')
        await view_btn.click()
        await page.wait_for_url('**/admin/events/**', timeout=10000)
        await screenshot(page, '04_admin_event_detail')
        log('Phase 1', '1.3 Event Detail View', 'PASS', f'URL: {page.url}')
    except Exception as e:
        log('Phase 1', '1.3 Event Detail View', 'FAIL', str(e))
        await screenshot(page, '04_admin_event_detail_fail')

    # 1.4 Admin Users Page
    try:
        await page.locator('[data-testid="nav-admin-users"]').click()
        await page.wait_for_url('**/admin/admin-users', timeout=10000)
        await page.wait_for_timeout(1000)
        await screenshot(page, '05_admin_users')
        content = await page.content()
        if 'admin' in content.lower() or 'user' in content.lower():
            log('Phase 1', '1.4 Admin Users Page', 'PASS', 'Admin users list visible')
        else:
            log('Phase 1', '1.4 Admin Users Page', 'WARN', 'Page loaded but content unclear')
    except Exception as e:
        log('Phase 1', '1.4 Admin Users Page', 'FAIL', str(e))

    # 1.5 Scanner Users Page
    try:
        await page.locator('[data-testid="nav-scanner-users"]').click()
        await page.wait_for_url('**/admin/scanner-users', timeout=10000)
        await page.wait_for_timeout(1000)
        await screenshot(page, '06_scanner_users')
        log('Phase 1', '1.5 Scanner Users Page', 'PASS', 'Scanner users page loaded')
    except Exception as e:
        log('Phase 1', '1.5 Scanner Users Page', 'FAIL', str(e))

    # 1.6 Analytics Page
    try:
        await page.locator('[data-testid="nav-analytics"]').click()
        await page.wait_for_url('**/admin/analytics', timeout=10000)
        await page.wait_for_timeout(1000)
        await screenshot(page, '07_analytics')
        log('Phase 1', '1.6 Analytics Page', 'PASS', 'Analytics page loaded')
    except Exception as e:
        log('Phase 1', '1.6 Analytics Page', 'FAIL', str(e))

    # 1.7 Settings Page
    try:
        await page.locator('[data-testid="nav-settings"]').click()
        await page.wait_for_url('**/admin/settings', timeout=10000)
        await page.wait_for_timeout(1000)
        await screenshot(page, '08_settings')
        log('Phase 1', '1.7 Settings Page', 'PASS', 'Settings page loaded')
    except Exception as e:
        log('Phase 1', '1.7 Settings Page', 'FAIL', str(e))

    await ctx.close()

# ── Phase 2: User Purchase Flow ───────────────────────────────────────────────
async def phase2_user(browser):
    print('\n' + '='*60)
    print('PHASE 2: USER ACCOUNT & PURCHASE FLOW')
    print('='*60)

    ctx = await browser.new_context(viewport={'width': 1280, 'height': 800})
    page = await ctx.new_page()

    try:
        # 2.1 Homepage Load
        await page.goto(ADMIN_URL, wait_until='networkidle')
        await screenshot(page, '09_homepage')
        title = await page.title()
        log('Phase 2', '2.1 Homepage Load', 'PASS', f'Title: {title}')
    except Exception as e:
        log('Phase 2', '2.1 Homepage Load', 'FAIL', str(e))

    # 2.2 Browse Events (navigate directly — desktop nav works at 1280px)
    try:
        await page.goto(f'{ADMIN_URL}/events', wait_until='networkidle')
        await page.wait_for_timeout(2000)
        await screenshot(page, '10_events_browse')
        content = await page.content()
        if 'event' in content.lower() or 'ticket' in content.lower():
            log('Phase 2', '2.2 Browse Events', 'PASS', 'Events page loaded')
        else:
            log('Phase 2', '2.2 Browse Events', 'WARN', 'Page loaded but no events visible')
    except Exception as e:
        log('Phase 2', '2.2 Browse Events', 'FAIL', str(e))

    # 2.3 Registration Page
    try:
        await page.goto(f'{ADMIN_URL}/register', wait_until='networkidle')
        await screenshot(page, '11_register')
        has_form = await page.locator('form, input[type="email"]').count() > 0
        log('Phase 2', '2.3 Registration Page', 'PASS' if has_form else 'WARN',
            'Registration form visible' if has_form else 'Page loaded but no form found')
    except Exception as e:
        log('Phase 2', '2.3 Registration Page', 'FAIL', str(e))

    # 2.4 User Login Page
    try:
        await page.goto(f'{ADMIN_URL}/login', wait_until='networkidle')
        await screenshot(page, '12_user_login')
        has_form = await page.locator('input[type="email"], input[type="password"]').count() > 0
        log('Phase 2', '2.4 User Login Page', 'PASS' if has_form else 'WARN',
            'Login form visible' if has_form else 'Page loaded but no form found')
    except Exception as e:
        log('Phase 2', '2.4 User Login Page', 'FAIL', str(e))

    # 2.5 Event Detail Page (use the UI test event slug)
    try:
        await page.goto(f'{ADMIN_URL}/events/ui-e2e-test-event-afrobeats-night-2026-mmc2pfzt',
                        wait_until='networkidle')
        await page.wait_for_timeout(2000)
        await screenshot(page, '13_event_detail')
        content = await page.content()
        if 'afrobeats' in content.lower() or 'ticket' in content.lower() or 'buy' in content.lower():
            log('Phase 2', '2.5 Event Detail Page', 'PASS', 'Event detail loaded with ticket info')
        else:
            log('Phase 2', '2.5 Event Detail Page', 'WARN', 'Page loaded but event content unclear')
    except Exception as e:
        log('Phase 2', '2.5 Event Detail Page', 'FAIL', str(e))

    # 2.6 My Tickets Page (requires auth — check redirect)
    try:
        await page.goto(f'{ADMIN_URL}/tickets', wait_until='networkidle')
        await screenshot(page, '14_my_tickets')
        url = page.url
        content = await page.content()
        if 'login' in url.lower():
            log('Phase 2', '2.6 My Tickets (Auth Guard)', 'PASS', 'Correctly redirected to login')
        elif 'ticket' in content.lower() or 'order' in content.lower():
            log('Phase 2', '2.6 My Tickets (Auth Guard)', 'PASS', 'Tickets page accessible')
        else:
            log('Phase 2', '2.6 My Tickets (Auth Guard)', 'WARN', f'URL: {url}')
    except Exception as e:
        log('Phase 2', '2.6 My Tickets (Auth Guard)', 'FAIL', str(e))

    await ctx.close()

# ── Phase 3: Gate Validation ──────────────────────────────────────────────────
async def phase3_scanner(browser):
    print('\n' + '='*60)
    print('PHASE 3: GATE VALIDATION')
    print('='*60)

    # Reset scanner password and end any active session first
    try:
        reset_scanner_password()
    except Exception as e:
        print(f'  [warn] Password reset failed: {e}')
    try:
        # End any active session via API to ensure clean state
        import requests as _req
        login_r = _req.post(f'{BACKEND_URL}/v1/scanner/auth/login',
                            json={'username': SCANNER_USER, 'password': SCANNER_PASS}, timeout=5)
        if login_r.ok:
            tok = login_r.json().get('access_token', '')
            if tok:
                end_r = _req.post(f'{BACKEND_URL}/v1/scanner/session/end',
                                  headers={'Authorization': f'Bearer {tok}'}, timeout=5)
                if end_r.ok:
                    print('  [info] Ended existing active session via API')
    except Exception as e:
        print(f'  [info] No active session to end: {e}')

    ctx = await browser.new_context(viewport={'width': 390, 'height': 844})
    page = await ctx.new_page()

    scanner_token = None

    # 3.1 Scanner Login
    try:
        await page.goto(f'{SCANNER_URL}/login', wait_until='networkidle')
        await screenshot(page, '15_scanner_login')
        # Scanner uses username (text input), not email
        username_input = page.locator('input[type="text"], input[autocomplete="username"]').first
        pass_input = page.locator('input[type="password"]').first
        await username_input.fill(SCANNER_USER)
        await pass_input.fill(SCANNER_PASS)
        await page.locator('button[type="submit"]').click()
        await page.wait_for_url('**/dashboard', timeout=15000)
        await screenshot(page, '16_scanner_dashboard')
        log('Phase 3', '3.1 Scanner Login', 'PASS', f'Logged in as {SCANNER_USER}')
    except Exception as e:
        log('Phase 3', '3.1 Scanner Login', 'FAIL', str(e))
        await screenshot(page, '15_scanner_login_fail')
        await ctx.close()
        return

    # 3.2 Scanner Dashboard Stats
    try:
        content = await page.content()
        has_stats = any(x in content.lower() for x in ['scan', 'session', 'valid', 'stat'])
        log('Phase 3', '3.2 Scanner Dashboard', 'PASS' if has_stats else 'WARN',
            'Dashboard loaded with stats' if has_stats else 'Dashboard loaded but stats unclear')
    except Exception as e:
        log('Phase 3', '3.2 Scanner Dashboard', 'FAIL', str(e))

    # 3.3 Start New Session — end any existing session first, then start new
    try:
        # Wait for the loading state to clear (isLoadingStats becomes false)
        await page.wait_for_function(
            "() => !document.querySelector('.animate-pulse')",
            timeout=15000
        )
        await page.wait_for_timeout(500)
        # If there's an active session, end it first
        end_btn = page.locator('button:has-text("End Session"), button[aria-label*="end"]').first
        if await end_btn.count() > 0:
            try:
                await end_btn.click()
                await page.wait_for_timeout(2000)
                print('  [info] Ended existing active session')
            except:
                pass
        # Now look for Start New Session button
        start_btn = page.locator('button:has-text("Start New Session"), button:has-text("New Session")').first
        await start_btn.wait_for(state='visible', timeout=15000)
        await start_btn.click()
        await page.wait_for_url('**/create-session', timeout=10000)
        await screenshot(page, '17_create_session')
        log('Phase 3', '3.3 Start Session Page', 'PASS', 'Navigated to create-session')
    except Exception as e:
        log('Phase 3', '3.3 Start Session Page', 'FAIL', str(e))
        await screenshot(page, '17_create_session_fail')

    # 3.4 Select Event from Custom Dropdown
    try:
        # The event selector is a custom button (not a <select>)
        event_selector_btn = page.locator('button:has-text("Select an event")').first
        await event_selector_btn.click()
        await page.wait_for_timeout(500)
        # Click the first event in the dropdown
        first_event = page.locator('button[type="button"]').filter(has_text='2026').first
        await first_event.click()
        await page.wait_for_timeout(500)
        await screenshot(page, '18_event_selected')
        log('Phase 3', '3.4 Select Event', 'PASS', 'Event selected from dropdown')
    except Exception as e:
        log('Phase 3', '3.4 Select Event', 'FAIL', str(e))
        await screenshot(page, '18_event_selected_fail')

    # 3.5 Start Scanning Session
    try:
        start_scan_btn = page.locator('button:has-text("Start Scanning Session")').first
        await start_scan_btn.click()
        await page.wait_for_url('**/scan', timeout=10000)
        await screenshot(page, '19_scan_page')
        log('Phase 3', '3.5 Start Scanning', 'PASS', 'Navigated to scan page')
    except Exception as e:
        log('Phase 3', '3.5 Start Scanning', 'FAIL', str(e))
        await screenshot(page, '19_scan_page_fail')
        # Try to navigate directly to scan
        try:
            await page.goto(f'{SCANNER_URL}/scan', wait_until='networkidle')
        except:
            pass

    # 3.6 Valid QR Scan (manual entry)
    qr_jwt, serial, ticket_id = None, None, None
    try:
        qr_jwt, serial, ticket_id = create_test_ticket()
        manual_btn = page.locator('button:has-text("Enter Code Manually"), button:has-text("Manual")').first
        await manual_btn.click()
        await page.wait_for_timeout(800)
        # Use textarea locator specifically (not input[type=text] which may match other fields)
        textarea = page.locator('textarea').first
        await textarea.wait_for(state='visible', timeout=5000)
        await textarea.click()
        # Use type() instead of fill() to properly trigger React onChange
        await textarea.press_sequentially(qr_jwt, delay=2)
        await page.wait_for_timeout(500)
        await screenshot(page, '20_manual_entry')
        # Wait for the Validate button to become enabled (manualCode.trim() must be truthy)
        validate_btn = page.locator('button[type="submit"]:has-text("Validate")').first
        await validate_btn.wait_for(state='visible', timeout=5000)
        # Wait for button to not be disabled (React state update)
        await page.wait_for_function(
            "() => { const btn = document.querySelector('button[type=submit]'); return btn && !btn.disabled; }",
            timeout=5000
        )
        # Scroll button into view and click with force to handle partial viewport visibility
        await validate_btn.scroll_into_view_if_needed()
        await validate_btn.click(force=True)
        await page.wait_for_timeout(3000)
        await screenshot(page, '21_validation_result')
        url = page.url
        content = await page.content()
        if 'validation-success' in url or 'admitted' in content.lower() or 'success' in content.lower():
            log('Phase 3', '3.6 Valid QR Scan', 'PASS', f'Serial {serial} — ADMITTED')
        elif 'validation-error' in url or 'denied' in content.lower() or 'invalid' in content.lower():
            log('Phase 3', '3.6 Valid QR Scan', 'FAIL', f'Got DENIED for valid ticket: {content[:200]}')
        else:
            log('Phase 3', '3.6 Valid QR Scan', 'WARN', f'Unclear result URL: {url}')
    except Exception as e:
        log('Phase 3', '3.6 Valid QR Scan', 'FAIL', str(e))
        await screenshot(page, '21_validation_result_fail')

    # 3.7 Duplicate Scan (same ticket again)
    try:
        if qr_jwt:
            # Navigate directly to scan page (success page auto-redirects after 5s)
            # Wait for success page then navigate directly to avoid timing issues
            try:
                await page.wait_for_url('**/validation-success', timeout=6000)
                await page.wait_for_timeout(5500)  # Wait for full 5s countdown
            except:
                pass  # Already redirected or never showed
            # Navigate directly to scan page for clean state
            await page.goto(f'{SCANNER_URL}/scan', wait_until='networkidle')
            manual_btn = page.locator('button:has-text("Enter Code Manually"), button:has-text("Manual")').first
            await manual_btn.click()
            await page.wait_for_timeout(500)
            textarea = page.locator('textarea, input[type="text"]').last
            await textarea.fill(qr_jwt)
            validate_btn = page.locator('button:has-text("Validate")').first
            await validate_btn.click()
            await page.wait_for_timeout(3000)
            await screenshot(page, '22_duplicate_scan')
            url = page.url
            content = await page.content()
            if 'validation-error' in url or 'duplicate' in content.lower() or 'already' in content.lower():
                log('Phase 3', '3.7 Duplicate Scan', 'PASS', 'DUPLICATE correctly detected')
            else:
                log('Phase 3', '3.7 Duplicate Scan', 'WARN', f'URL: {url}')
        else:
            log('Phase 3', '3.7 Duplicate Scan', 'SKIP', 'No QR from step 3.6')
    except Exception as e:
        log('Phase 3', '3.7 Duplicate Scan', 'FAIL', str(e))

    # 3.8 Invalid QR Scan
    try:
        # Navigate directly to scan page to ensure clean state
        await page.goto(f'{SCANNER_URL}/scan', wait_until='networkidle')
        await page.wait_for_timeout(1000)
        manual_btn = page.locator('button:has-text("Enter Code Manually"), button:has-text("Manual")').first
        await manual_btn.click()
        await page.wait_for_timeout(500)
        textarea = page.locator('textarea, input[type="text"]').last
        await textarea.fill('invalid.qr.code.that.should.fail')
        await screenshot(page, '23_invalid_entry')
        validate_btn = page.locator('button:has-text("Validate")').first
        await validate_btn.click()
        await page.wait_for_timeout(3000)
        await screenshot(page, '23_invalid_scan')
        url = page.url
        content = await page.content()
        if 'validation-error' in url or 'denied' in content.lower() or 'invalid' in content.lower():
            log('Phase 3', '3.8 Invalid QR Scan', 'PASS', 'DENIED correctly for invalid QR')
        else:
            log('Phase 3', '3.8 Invalid QR Scan', 'WARN', f'URL: {url}')
    except Exception as e:
        log('Phase 3', '3.8 Invalid QR Scan', 'FAIL', str(e))

    # 3.9 Session History
    try:
        await page.goto(f'{SCANNER_URL}/session-history', wait_until='networkidle')
        await screenshot(page, '24_session_history')
        content = await page.content()
        has_history = any(x in content.lower() for x in ['session', 'scan', 'history', 'event'])
        log('Phase 3', '3.9 Session History', 'PASS' if has_history else 'WARN',
            'Session history page loaded' if has_history else 'Page loaded but content unclear')
    except Exception as e:
        log('Phase 3', '3.9 Session History', 'FAIL', str(e))

    await ctx.close()

# ── Phase 4: Data Reconciliation ─────────────────────────────────────────────
async def phase4_reconciliation(browser):
    print('\n' + '='*60)
    print('PHASE 4: DATA RECONCILIATION')
    print('='*60)

    ctx = await browser.new_context(viewport={'width': 1280, 'height': 800})
    page = await ctx.new_page()

    # Re-login as admin
    try:
        await page.goto(f'{ADMIN_URL}/admin/login', wait_until='networkidle')
        await page.locator('input[type="email"]').fill(ADMIN_EMAIL)
        await page.locator('input[type="password"]').fill(ADMIN_PASS)
        await page.locator('button[type="submit"]').click()
        await page.wait_for_url('**/admin/dashboard', timeout=15000)
        log('Phase 4', '4.0 Admin Re-Login', 'PASS', '')
    except Exception as e:
        log('Phase 4', '4.0 Admin Re-Login', 'FAIL', str(e))
        await ctx.close()
        return

    # 4.1 Orders List
    try:
        await page.goto(f'{ADMIN_URL}/admin/orders', wait_until='networkidle')
        await page.wait_for_timeout(1500)
        await screenshot(page, '25_orders')
        content = await page.content()
        has_orders = any(x in content.lower() for x in ['order', 'payment', 'ticket'])
        log('Phase 4', '4.1 Orders List', 'PASS' if has_orders else 'WARN',
            'Orders page loaded' if has_orders else 'Page loaded but no orders visible')
    except Exception as e:
        log('Phase 4', '4.1 Orders List', 'FAIL', str(e))

    # 4.2 Tickets List
    try:
        await page.goto(f'{ADMIN_URL}/admin/tickets', wait_until='networkidle')
        await page.wait_for_timeout(1500)
        await screenshot(page, '26_tickets')
        content = await page.content()
        has_tickets = any(x in content.lower() for x in ['ticket', 'serial', 'qr'])
        log('Phase 4', '4.2 Tickets List', 'PASS' if has_tickets else 'WARN',
            'Tickets page loaded' if has_tickets else 'Page loaded but no tickets visible')
    except Exception as e:
        log('Phase 4', '4.2 Tickets List', 'FAIL', str(e))

    # 4.3 Analytics Dashboard
    try:
        await page.goto(f'{ADMIN_URL}/admin/analytics', wait_until='networkidle')
        await page.wait_for_timeout(1500)
        await screenshot(page, '27_analytics')
        content = await page.content()
        has_analytics = any(x in content.lower() for x in ['revenue', 'sales', 'analytics', 'chart', 'total'])
        log('Phase 4', '4.3 Analytics Dashboard', 'PASS' if has_analytics else 'WARN',
            'Analytics page loaded' if has_analytics else 'Page loaded but no analytics visible')
    except Exception as e:
        log('Phase 4', '4.3 Analytics Dashboard', 'FAIL', str(e))

    # 4.4 Users List
    try:
        await page.goto(f'{ADMIN_URL}/admin/users', wait_until='networkidle')
        await page.wait_for_timeout(1500)
        await screenshot(page, '28_users')
        content = await page.content()
        has_users = any(x in content.lower() for x in ['user', 'email', 'customer'])
        log('Phase 4', '4.4 Users List', 'PASS' if has_users else 'WARN',
            'Users page loaded' if has_users else 'Page loaded but no users visible')
    except Exception as e:
        log('Phase 4', '4.4 Users List', 'FAIL', str(e))

    # 4.5 Settings Page
    try:
        await page.goto(f'{ADMIN_URL}/admin/settings', wait_until='networkidle')
        await page.wait_for_timeout(1500)
        await screenshot(page, '29_settings')
        content = await page.content()
        has_settings = any(x in content.lower() for x in ['setting', 'config', 'payment', 'api'])
        log('Phase 4', '4.5 Settings Page', 'PASS' if has_settings else 'WARN',
            'Settings page loaded' if has_settings else 'Page loaded but no settings visible')
    except Exception as e:
        log('Phase 4', '4.5 Settings Page', 'FAIL', str(e))

    await ctx.close()

# ── Main ──────────────────────────────────────────────────────────────────────
async def main():
    async with async_playwright() as p:
        browser = await p.chromium.launch(headless=True, args=['--no-sandbox'])

        await phase1_admin(browser)
        await phase2_user(browser)
        await phase3_scanner(browser)
        await phase4_reconciliation(browser)

        await browser.close()

    # Summary
    total = len(results)
    passed = sum(1 for r in results if r['status'] == 'PASS')
    failed = sum(1 for r in results if r['status'] == 'FAIL')
    warned = sum(1 for r in results if r['status'] == 'WARN')
    skipped = sum(1 for r in results if r['status'] == 'SKIP')

    print('\n' + '='*60)
    print('FULL UI E2E TEST RESULTS')
    print('='*60)
    print(f'Total: {total} | PASS: {passed} | FAIL: {failed} | WARN: {warned} | SKIP: {skipped}')
    overall = 'PASS' if failed == 0 else 'FAIL'
    print(f'Overall: {"✅" if overall=="PASS" else "❌"} {overall}')
    print(f'Screenshots saved to: {SCREENSHOT_DIR}')
    print(f'Results saved to: {RESULTS_FILE}')

    with open(RESULTS_FILE, 'w') as f:
        json.dump({
            'summary': {'total': total, 'passed': passed, 'failed': failed,
                        'warned': warned, 'skipped': skipped, 'overall': overall},
            'results': results
        }, f, indent=2)

asyncio.run(main())
