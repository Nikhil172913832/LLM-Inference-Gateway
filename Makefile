.PHONY: proto build run test clean docker

PROTO_DIR := proto/gateway/v1
PROTO_OUT := proto/gateway/v1

proto:
	protoc \
		--go_out=. --go_opt=paths=source_relative \
		--go-grpc_out=. --go-grpc_opt=paths=source_relative \
		$(PROTO_DIR)/gateway.proto

build:
	go build -o bin/gateway ./cmd/gateway
	go build -o bin/mockbackend ./cmd/mockbackend

run:
	go run ./cmd/gateway

run-mock:
	go run ./cmd/mockbackend

test:
	go test ./... -v -race

clean:
	rm -rf bin/

lint:
	golangci-lint run ./...

docker:
	docker-compose -f deployments/docker-compose.yml up --build
