# Build stage
FROM golang:1.24-alpine AS builder

WORKDIR /app

# Install build dependencies
RUN apk add --no-cache gcc musl-dev

# Copy go mod and sum files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build the f1 service
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/bin/f1 ./cmd/f1/main.go

# Final stage
FROM alpine:latest

WORKDIR /app

# Install runtime dependencies (if any)
RUN apk add --no-cache ca-certificates

# Copy the binary from the builder stage
COPY --from=builder /app/bin/f1 /app/f1

# Expose the default port
EXPOSE 3000

# Run the f1 service
CMD ["./f1"]
