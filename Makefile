GO ?= go
BIN := bin
MODULE := github.com/Mooncake12-star/go-gateway

.PHONY: all tidy build run-gateway run-user run-link proto docker-up docker-down test clean

all: tidy build

tidy:
	$(GO) mod tidy

build:
	@mkdir -p $(BIN)
	$(GO) build -o $(BIN)/gateway.exe ./cmd/gateway
	$(GO) build -o $(BIN)/user.exe ./cmd/user
	$(GO) build -o $(BIN)/link.exe ./cmd/link

run-gateway:
	$(GO) run ./cmd/gateway -config configs/gateway.yaml

run-user:
	$(GO) run ./cmd/user -config configs/user.yaml

run-link:
	$(GO) run ./cmd/link -config configs/link.yaml

proto:
	protoc --go_out=. --go_opt=module=$(MODULE) --go-grpc_out=. --go-grpc_opt=module=$(MODULE) proto/*.proto

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down

test:
	$(GO) test ./...

clean:
	rm -rf $(BIN)
