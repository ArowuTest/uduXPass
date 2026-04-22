# ── uduXPass Backend (Go) — Render-compatible single-stage build ──────────────
# Simple, reliable single-stage build for Render free tier.
# For local dev with hot-reload, use docker-compose.yml which targets 'development'.

FROM golang:1.23-alpine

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

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

CMD ["./server"]
