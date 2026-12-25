# Stage 1: Build frontend with Node.js
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder

WORKDIR /app/web

# Copy frontend package files
COPY web/package*.json ./

# Install frontend dependencies
RUN npm ci

# Copy frontend source code
COPY web/ ./

# Build frontend
RUN npm run build

# Stage 2: Build Go backend
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go-builder

ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /app

# Copy go mod files
COPY go.mod go.sum ./

# Download Go dependencies
RUN go mod download

# Copy Go source code
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY pkg/ ./pkg/

# Copy built frontend files from previous stage
COPY --from=frontend-builder /app/web/dist ./cmd/dcrpulse/web/dist

# Build Go binary with embedded frontend
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build ./cmd/dcrpulse

# Stage 3: Runtime
FROM alpine:latest

RUN apk --no-cache add ca-certificates

WORKDIR /app

# Copy the binary from go-builder
COPY --from=go-builder /app/dcrpulse .
RUN chown 1000:1000 /app/dcrpulse

# Create the writable config dir owned by the runtime UID so a fresh named
# volume gets the right ownership when first mounted.
RUN mkdir -p /dashboard-data && chown 1000:1000 /dashboard-data

RUN mkdir -p /app-data/dcrlnd /app-data/brclientd && chown -R 1000:1000 /app-data

# Switch to UID 1000 for Umbrel compatibility
USER 1000

# Default PORT is 8080 (packaging overlays like Umbrel/ZimaOS override PORT)
EXPOSE 8080

# Run the application
CMD ["./dcrpulse"]

