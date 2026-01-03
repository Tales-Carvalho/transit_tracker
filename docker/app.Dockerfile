# Stage 1: Build the Go application
FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Build the static binary
RUN CGO_ENABLED=0 GOOS=linux go build -a -o main .

# Stage 2: Create the final, minimal image
FROM alpine:latest
WORKDIR /root/
# Copy the built binary from the 'builder' stage
RUN apk add --no-cache tzdata
COPY --from=builder /app/main .
EXPOSE 8080
CMD ["./main"]

