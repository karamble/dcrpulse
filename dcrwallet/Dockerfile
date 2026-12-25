# Dockerfile for building dcrwallet from source
# Based on dcrwallet repository: https://github.com/decred/dcrwallet
# Pattern follows dcrd setup for consistency

# Build stage
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH

# Install build dependencies
RUN apk add --no-cache git openssl

# Set working directory
WORKDIR /go/src/github.com/decred

# Clone the dcrwallet repository
ARG DCRWALLET_VERSION=release-v2.1.7
RUN git clone --depth 1 --branch ${DCRWALLET_VERSION} https://github.com/decred/dcrwallet.git

# Build dcrwallet
WORKDIR /go/src/github.com/decred/dcrwallet
COPY deps/${DCRWALLET_VERSION}.mod go.mod
COPY deps/${DCRWALLET_VERSION}.sum go.sum
RUN mkdir -p /out && CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -o /out/dcrwallet .

# Build dcrctl for wallet commands (from dcrctl repo)
WORKDIR /go/src/github.com/decred
RUN git clone --depth 1 --branch ${DCRWALLET_VERSION} https://github.com/decred/dcrctl.git || echo "dcrctl clone may have failed"

# Build dcrctl if repository was cloned successfully
WORKDIR /go/src/github.com/decred/dcrctl
RUN if [ -f "go.mod" ]; then CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -o /out/dcrctl .; else \
    echo '#!/bin/sh' > /out/dcrctl && \
    echo 'echo "dcrctl not available"' >> /out/dcrctl && \
    chmod +x /out/dcrctl; fi

# Runtime stage
FROM alpine:latest

# Install runtime dependencies (netcat-openbsd provides `nc -z` for the healthcheck)
RUN apk add --no-cache ca-certificates tzdata curl openssl netcat-openbsd jq

# Copy binaries from builder
COPY --from=builder /out/dcrwallet /usr/local/bin/
COPY --from=builder /out/dcrctl /usr/local/bin/

# Copy entrypoint script
COPY docker-entrypoint.sh /usr/local/bin/
RUN chmod +x /usr/local/bin/docker-entrypoint.sh
COPY --chmod=755 healthcheck.sh /usr/local/bin/healthcheck
ENV HEALTHCHECK_STATE=/app-data/dcrwallet/control/state.json HEALTHCHECK_PORT=9111 HEALTHCHECK_PROBE=tcp

RUN mkdir -p /app-data && chown 1000:1000 /app-data

# Switch to UID 1000 for Umbrel compatibility
USER 1000
WORKDIR /app

# Expose ports
# 9110 - Mainnet RPC
# 9111 - Mainnet gRPC
# 19110 - Testnet RPC
# 19111 - Testnet gRPC
EXPOSE 9110 9111 19110 19111

# Use entrypoint script
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
