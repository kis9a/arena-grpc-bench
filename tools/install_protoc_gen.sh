#!/usr/bin/env bash
set -euo pipefail
# protoc-gen-go / protoc-gen-go-grpc を導入（既に入っていればスキップ）
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.34.2
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.4.0
echo "OK: protoc plugins installed to $(go env GOPATH)/bin"