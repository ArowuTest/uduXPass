# ── uduXPass Backend (Go) ─────────────────────────────────────────────────────
# Multi-stage Dockerfile:
#   stage: deps        — download Go modules (cache layer)
#   stage: development — hot-reload via Air (used by docker-compose dev)
#   stage: builder     — compile production binary
#   stage: production  — minimal distroless runtime image (~20 MB)
#
# Build:
#   docker build --target production -t uduxpass-backend .
# Dev (docker compose):
#   docker compose up backend     # automatically uses 'development' target

# ── 1. Module cache ──────────────────────────────────────────────────────────
FROM golang:1.23-alpine AS deps

WORKDIR /app

RUN apk add --no-cache git ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download && go mod verify

# ── 2. Development (hot-reload with Air) ─────────────────────────────────────
FROM deps AS development

# Install Air for hot-reloading
RUN go install github.com/air-verse/air@v1.61.7

WORKDIR /app

# Copy source (will be overridden by bind-mount in docker-compose)
COPY . .

EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=5s --start-period=30s --retries=5 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

CMD ["air", "-c", ".air.toml"]

# ── 3. Production builder ─────────────────────────────────────────────────────
FROM deps AS builder

WORKDIR /app

COPY . .

# Build hardened binary: no CGO, stripped debug info, reproducible
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build \
      -trimpath \
      -ldflags="-w -s -X main.version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)" \
      -o /bin/server \
      ./cmd/main.go

# ── 4. Production runtime (distroless) ───────────────────────────────────────
FROM gcr.io/distroless/static-debian12:nonroot AS production

# Copy timezone data (needed for time.LoadLocation)
COPY --from=deps /usr/share/zoneinfo /usr/share/zoneinfo

# Copy TLS root CAs
COPY --from=deps /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

# Copy compiled binary
COPY --from=builder /bin/server /server

# Copy migration files — backend runs migrations on startup
COPY --from=builder /app/migrations /migrations

# Distroless nonroot runs as uid 65532 — no USER directive needed

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["/server", "-healthcheck"]

CMD ["/server"]
