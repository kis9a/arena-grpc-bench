BIN_DIR := bin

.PHONY: all proto server client clean bench-gc

all: proto server client

proto:
	@mkdir -p gen/bench/v1
	protoc --go_out=. --go-grpc_out=. proto/bench.proto
	@if [ -d "github.com/kis9a/arena-grpc-bench/gen" ]; then \
		mv github.com/kis9a/arena-grpc-bench/gen/bench/v1/* gen/bench/v1/ 2>/dev/null || true; \
		rm -rf github.com; \
	fi

server:
	go build -o $(BIN_DIR)/server ./cmd/server

client:
	go build -o $(BIN_DIR)/client ./cmd/client

clean:
	rm -rf $(BIN_DIR)
	rm -rf gen

bench-gc:
	./scripts/compare_gc.sh
