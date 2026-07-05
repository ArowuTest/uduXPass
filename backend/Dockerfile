# ── uduXPass Backend (Go) — Render-compatible single-stage build ──────────────
# Simple, reliable single-stage build for Render free tier.
# For local dev with hot-reload, use docker-compose.yml which targets 'development'.

FROM golang:1.25-alpine

WORKDIR /app

# Install dependencies
RUN apk add --no-cache ca-certificates tzdata wget git

# Copy go module files and download dependencies
COPY go.mod go.sum ./
RUN go mod download && go mod verify

# Copy source code
COPY . .

# Build the binary
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-w -s" -o server ./cmd/main.go

# Render uses PORT=10000 by default; expose it
EXPOSE 10000

# Generous start-period: migrations run in the background after the server
# starts, so the health check must not fire until the server is fully up.
# On a fresh DB with 29 migrations this can take 30-60 s.
HEALTHCHECK --interval=30s --timeout=10s --start-period=120s --retries=5 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:${PORT:-10000}/health || exit 1

CMD ["./server"]
