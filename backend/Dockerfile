# ── uduXPass Backend (Go) ─────────────────────────────────────────────────────
# Multi-stage Dockerfile:
#   stage: deps        — download Go modules (cache layer)
#   stage: development — hot-reload via Air (used by docker-compose dev)
#   stage: builder     — compile production binary
#   stage: production  — minimal Alpine runtime (~25 MB) — Render compatible

# ── 1. Module cache ──────────────────────────────────────────────────────────
FROM golang:1.23-alpine AS deps

WORKDIR /app

RUN apk add --no-cache git ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download && go mod verify

# ── 2. Development (hot-reload with Air) ─────────────────────────────────────
FROM deps AS development

RUN go install github.com/air-verse/air@v1.61.7

WORKDIR /app
COPY . .

EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=5s --start-period=30s --retries=5 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

CMD ["air", "-c", ".air.toml"]

# ── 3. Production builder ─────────────────────────────────────────────────────
FROM deps AS builder

WORKDIR /app
COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build \
      -trimpath \
      -ldflags="-w -s" \
      -o /bin/server \
      ./cmd/main.go

# ── 4. Production runtime (Alpine) ───────────────────────────────────────────
FROM alpine:3.20 AS production

# Install runtime dependencies
RUN apk --no-cache add ca-certificates tzdata wget

# Non-root user
RUN addgroup -S appgroup && adduser -S appuser -G appgroup

WORKDIR /app

# Copy binary and migrations
COPY --from=builder /bin/server ./server
COPY --from=builder /app/migrations ./migrations

# Own all files
RUN chown -R appuser:appgroup /app

USER appuser

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

CMD ["./server"]
