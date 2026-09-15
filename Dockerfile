# Stage 1: Build static binary
FROM golang:alpine AS builder

WORKDIR /build

# Install build dependencies
RUN apk add --no-cache git

# Copy dependency manifests
COPY go.mod go.sum ./
RUN go mod download

# Copy source tree
COPY . .

# Build pure static Grove single binary (Rule 86: CGO_ENABLED=0)
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -buildvcs=false -o /build/bin/grove ./cmd/grove

# Stage 2: Minimal runtime image
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

# Copy compiled binary from builder
COPY --from=builder /build/bin/grove /usr/local/bin/grove

# Expose HTTP Gateway, RPC and Metrics ports
EXPOSE 8080 8881 8882 8883 8884

ENTRYPOINT ["grove"]
CMD ["run", "--mode=monolith", "--port=8080"]
