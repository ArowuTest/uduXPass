# uduXPass Backend — Render-compatible build.

FROM golang:1.26.12-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd

WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata wget git

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .

# Build the command package, not only cmd/main.go. Companion files in cmd —
# including the production fail-closed configuration guard — must be linked
# into the deployed binary.
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-w -s" -o server ./cmd

EXPOSE 10000

HEALTHCHECK --interval=30s --timeout=10s --start-period=120s --retries=5 \
  CMD wget --no-verbose --tries=1 --spider http://localhost:${PORT:-10000}/health || exit 1

CMD ["./server"]
