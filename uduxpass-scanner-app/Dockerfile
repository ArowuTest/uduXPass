# ── uduXPass Scanner PWA ──────────────────────────────────────────────────
# Multi-stage build:
#   Stage 1 (deps)    — install node_modules
#   Stage 2 (builder) — vite build + esbuild server bundle
#   Stage 3 (runner)  — minimal Node runtime (~120 MB total)
#
# The scanner is a Vite React PWA served by a lightweight Express server.
# It is deployed SEPARATELY from the main web app at scanner.uduxpass.com.

FROM node:22-alpine AS deps
WORKDIR /app
COPY package.json package-lock.json* ./
RUN npm ci --prefer-offline

# ── Build ──────────────────────────────────────────────────────────────────
FROM node:22-alpine AS builder
WORKDIR /app

ARG VITE_API_BASE_URL=https://api.uduxpass.com
ENV VITE_API_BASE_URL=$VITE_API_BASE_URL
ENV NODE_ENV=production

COPY --from=deps /app/node_modules ./node_modules
COPY . .

# Build Vite PWA (outputs to dist/public) + Express server (outputs to dist/)
RUN npm run build

# ── Runtime ────────────────────────────────────────────────────────────────
FROM node:22-alpine AS runner
WORKDIR /app

ENV NODE_ENV=production
ENV PORT=3001

# Non-root user
RUN addgroup --system --gid 1001 nodejs && \
    adduser  --system --uid 1001 scanner

# Copy only production output
COPY --from=builder --chown=scanner:nodejs /app/dist ./dist
COPY --from=builder --chown=scanner:nodejs /app/package.json ./

# Install only production deps for the server
RUN npm install --omit=dev --prefer-offline --ignore-scripts

USER scanner

EXPOSE 3001

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://localhost:3001/ || exit 1

CMD ["node", "dist/index.js"]
