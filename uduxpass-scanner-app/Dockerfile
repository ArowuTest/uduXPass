# ── uduXPass Scanner PWA ──────────────────────────────────────────────────────
# Multi-stage build:
#   Stage 1 (deps)    — install node_modules (cached layer)
#   Stage 2 (builder) — vite build → dist/public/ + esbuild server → dist/index.js
#   Stage 3 (runner)  — minimal Node runtime serving the PWA via Express
#
# The scanner PWA is deployed SEPARATELY from the main web app.
# Production URL:  https://scanner.uduxpass.com (or https://uduxpass-scanner.vercel.app)
# Local dev URL:   http://localhost:3001
#
# Build:
#   docker build --build-arg VITE_API_BASE_URL=https://api.uduxpass.com -t uduxpass-scanner .
# Run:
#   docker run -p 3001:3001 uduxpass-scanner

# ── 1. Deps ───────────────────────────────────────────────────────────────────
FROM node:22-alpine AS deps
WORKDIR /app

COPY package.json package-lock.json* ./
RUN npm ci --prefer-offline

# ── 2. Build ─────────────────────────────────────────────────────────────────
FROM node:22-alpine AS builder
WORKDIR /app

ARG VITE_API_BASE_URL=https://api.uduxpass.com
ENV VITE_API_BASE_URL=$VITE_API_BASE_URL
ENV NODE_ENV=production

COPY --from=deps /app/node_modules ./node_modules
COPY . .

# Vite → dist/public/   esbuild → dist/index.js
RUN npm run build

# ── 3. Runtime ────────────────────────────────────────────────────────────────
FROM node:22-alpine AS runner
WORKDIR /app

ENV NODE_ENV=production
ENV PORT=3001

RUN addgroup --system --gid 1001 nodejs && \
    adduser  --system --uid 1001 scanner

# Copy compiled Express server + built PWA assets
COPY --from=builder --chown=scanner:nodejs /app/dist ./dist
COPY --from=builder --chown=scanner:nodejs /app/package.json ./

# Only production deps needed for the Express server
RUN npm install --omit=dev --prefer-offline --ignore-scripts

USER scanner

EXPOSE 3001

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:3001/ || exit 1

CMD ["node", "dist/index.js"]
