# uduXPass — Deployment Guide

## Architecture Overview

```
┌─────────────────────────────────────────────────────────────────┐
│                         PRODUCTION                              │
│                                                                 │
│  uduxpass.vercel.app          scanner.uduxpass.vercel.app       │
│  ┌─────────────────┐          ┌─────────────────────┐          │
│  │  uduxpass-web   │          │ uduxpass-scanner-app│          │
│  │  (Next.js 14)   │          │   (Vite React PWA)  │          │
│  │  Vercel CDN     │          │   Vercel CDN        │          │
│  └────────┬────────┘          └──────────┬──────────┘          │
│           │ /api/v1/*                     │ /v1/*               │
│           └──────────────┬───────────────┘                     │
│                          ▼                                      │
│              uduxpass-api.onrender.com                          │
│              ┌──────────────────────┐                           │
│              │   Go Backend (Gin)   │                           │
│              │   Render web service │                           │
│              └──────────┬───────────┘                          │
│                         │                                       │
│              ┌──────────▼───────────┐                          │
│              │  PostgreSQL 16       │                           │
│              │  Render managed DB   │                           │
│              └──────────────────────┘                          │
└─────────────────────────────────────────────────────────────────┘
```

---

## Option 1: Local Docker Stack (fastest — no accounts needed)

### Prerequisites
- Docker Desktop (or Docker Engine + Compose plugin)
- Make sure ports 3000, 3001, 5432, 6379, 8080 are free

### Steps

```bash
# 1. Clone the repo
git clone https://github.com/ArowuTest/uduXPass.git
cd uduXPass

# 2. Create your .env from the safe defaults
cp .env.docker .env

# 3. (Optional) Add your Paystack test keys to .env
#    PAYSTACK_SECRET_KEY=sk_test_...
#    PAYSTACK_PUBLIC_KEY=pk_test_...

# 4. Start the full stack
docker compose up -d

# 5. Watch logs
docker compose logs -f

# 6. Open in browser
#    Web app:     http://localhost:3000
#    Scanner:     http://localhost:3001
#    Backend API: http://localhost:8080/health
#    Adminer DB:  docker compose --profile tools up -d adminer
#                 then: http://localhost:8081
```

### Hot-reload (backend only)
The backend uses [Air](https://github.com/air-verse/air) — any `.go` file change triggers
an automatic rebuild and restart inside the container.

For web/scanner changes, rebuild the specific service:
```bash
docker compose build web && docker compose up -d web
docker compose build scanner && docker compose up -d scanner
```

---

## Option 2: Deploy to Render + Vercel (staging/production)

### Step 1 — Deploy Backend to Render

1. Go to [render.com](https://render.com) → New → Blueprint
2. Connect your GitHub repo (`ArowuTest/uduXPass`)
3. Render will detect `render.yaml` and create:
   - `uduxpass-api` web service (Go, Docker)
   - `uduxpass-db` managed PostgreSQL
4. After creation, go to the `uduxpass-api` service → **Environment** tab
   and set ALL the `sync: false` variables:

| Variable | Value |
|---|---|
| `JWT_SECRET` | `openssl rand -hex 64` output |
| `TICKET_JWT_PRIVATE_KEY_PEM` | RSA private key (see below) |
| `TICKET_JWT_PUBLIC_KEY_PEM` | RSA public key (see below) |
| `CORS_ALLOWED_ORIGINS` | Set after Vercel gives you URLs |
| `BASE_URL` | `https://uduxpass-api.onrender.com` |
| `FRONTEND_URL` | `https://uduxpass.vercel.app` |
| `SCANNER_URL` | `https://uduxpass-scanner.vercel.app` |
| `PAYSTACK_SECRET_KEY` | Your `sk_test_*` key |
| `PAYSTACK_PUBLIC_KEY` | Your `pk_test_*` key |
| `PAYSTACK_WEBHOOK_SECRET` | From Paystack dashboard |
| `SMTP_HOST` | e.g. `smtp.sendgrid.net` |
| `SMTP_USER` | Your SMTP username |
| `SMTP_PASSWORD` | Your SMTP password |

**Generate RSA keys for ticket QR codes:**
```bash
openssl genrsa -out ticket_private.pem 2048
openssl rsa -in ticket_private.pem -pubout -out ticket_public.pem
# Paste the file contents into the env vars (keep the -----BEGIN...----- headers)
```

---

### Step 2 — Deploy uduxpass-web to Vercel

```bash
# Install Vercel CLI
npm i -g vercel

# Inside uduxpass-web/
cd uduxpass-web
vercel

# When prompted:
#   Link to existing project? No → create new
#   Project name: uduxpass-web
#   Framework: Next.js (auto-detected)
```

**Set environment variables in Vercel dashboard:**

| Variable | Value |
|---|---|
| `NEXT_PUBLIC_API_URL` | `https://uduxpass-api.onrender.com` |
| `NEXT_PUBLIC_APP_URL` | `https://uduxpass.vercel.app` |
| `NEXT_PUBLIC_PAYSTACK_PUBLIC_KEY` | Your `pk_test_*` key |

---

### Step 3 — Deploy uduxpass-scanner-app to Vercel

```bash
cd uduxpass-scanner-app
vercel

# Project name: uduxpass-scanner
# Framework: Vite (select "Other" if not listed)
# Build command: npm run build
# Output directory: dist/public
```

**Set environment variables in Vercel dashboard:**

| Variable | Value |
|---|---|
| `VITE_API_BASE_URL` | `https://uduxpass-api.onrender.com` |

---

### Step 4 — Configure GitHub Actions (CI/CD)

Add these secrets in GitHub → Settings → Secrets and Variables → Actions:

**Secrets (sensitive):**
| Secret | Where to get it |
|---|---|
| `RENDER_API_KEY` | Render → Account Settings → API Keys |
| `RENDER_DEPLOY_HOOK_BACKEND` | Render → uduxpass-api → Settings → Deploy Hook |
| `RENDER_BACKEND_SERVICE_ID` | Render → uduxpass-api → URL contains service ID |
| `VERCEL_TOKEN` | Vercel → Settings → Tokens |
| `VERCEL_ORG_ID` | `vercel whoami --token=...` or `.vercel/project.json` |
| `VERCEL_PROJECT_ID_WEB` | `.vercel/project.json` in uduxpass-web/ after `vercel link` |
| `VERCEL_PROJECT_ID_SCANNER` | `.vercel/project.json` in uduxpass-scanner-app/ after `vercel link` |

**Variables (non-sensitive):**
| Variable | Value |
|---|---|
| `RENDER_BACKEND_URL` | `https://uduxpass-api.onrender.com` |
| `VERCEL_WEB_URL` | `https://uduxpass.vercel.app` |
| `VERCEL_SCANNER_URL` | `https://uduxpass-scanner.vercel.app` |

Once set, every push to `main` that passes CI will automatically deploy all three services.

---

## Paystack Webhook Setup (Required for payments)

1. Go to [Paystack Dashboard](https://dashboard.paystack.com/#/settings/developer)
2. Set webhook URL to: `https://uduxpass-api.onrender.com/api/v1/webhooks/paystack`
3. Copy the webhook secret and set it as `PAYSTACK_WEBHOOK_SECRET` in Render

For local webhook testing, use [ngrok](https://ngrok.com):
```bash
ngrok http 8080
# Then set webhook URL in Paystack to: https://xxxx.ngrok.io/api/v1/webhooks/paystack
```

---

## Database Migrations

Migrations run automatically on backend startup (files in `backend/migrations/`).
They are idempotent — safe to run multiple times.

To run manually against Render's PostgreSQL:
```bash
# Get connection string from Render dashboard → uduxpass-db → Connection
psql "postgres://uduxpass:PASSWORD@HOST:PORT/uduxpass?sslmode=require" \
  -f backend/migrations/001_initial_schema.sql
```

---

## Health Checks

| Endpoint | Expected |
|---|---|
| `GET /health` (backend) | `{"status":"ok","database":true}` |
| `GET /` (web) | HTTP 200 |
| `GET /` (scanner) | HTTP 200 |

---

## Troubleshooting

**Backend won't start locally:**
```bash
docker compose logs backend
# Most likely: DATABASE_URL wrong or PostgreSQL not ready yet
```

**CORS errors in browser:**
- Ensure `CORS_ALLOWED_ORIGINS` in Render includes your exact Vercel URLs (no trailing slash)

**Paystack redirect goes to 404:**
- Check `FRONTEND_URL` is set correctly in Render — it's used to build the callback URL

**Scanner QR validation fails:**
- `TICKET_JWT_PUBLIC_KEY_PEM` must be the RSA public key (not private)
- `TICKET_JWT_PRIVATE_KEY_PEM` on backend must match the key used to sign QR codes

**PWA "Add to Home Screen" not appearing:**
- Service workers require HTTPS — this works on Vercel but NOT on `http://localhost`
