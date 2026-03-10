FROM golang:1.23-alpine AS builder

RUN apk add --no-cache git make protobuf-dev

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /bin/gateway ./cmd/gateway
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /bin/mockbackend ./cmd/mockbackend

# runtime
FROM alpine:3.19

RUN apk add --no-cache ca-certificates

COPY --from=builder /bin/gateway /usr/local/bin/gateway
COPY --from=builder /bin/mockbackend /usr/local/bin/mockbackend
COPY config.yaml /etc/gateway/config.yaml

EXPOSE 50051 9090

ENTRYPOINT ["gateway"]
