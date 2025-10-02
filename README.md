# arena-grpc-bench

gRPC サービスのレイテンシ/スループットを計測する最小ベンチマーク。Unary と双方向 Streaming に対応します。

## 要件
- Go 1.25+
- `protoc` と Go 用プラグイン（初回のみ）
  ```bash
  bash tools/install_protoc_gen.sh
  ```

## ビルド

```bash
make proto
make server client
```

## 使い方

### 1) サーバ起動

```bash
./bin/server -listen :50051 -workers 8 -cpu=true
# TLSを使う場合（任意）
# ./bin/server -listen :50051 -tls-cert server.crt -tls-key server.key -cpu=true
```

### 2) クライアント実行（Unary）

```bash
./bin/client -target 127.0.0.1:50051 -conns 16 -clients 128 -qps 2000 -payload 1024 -duration 30s -warmup 5s
```

### 3) クライアント実行（双方向ストリーミング）

```bash
./bin/client -target 127.0.0.1:50051 -conns 8 -clients 128 -qps 0 -payload 512 -duration 30s -stream
```

### 主なフラグ

* `-qps`: 全体の QPS（0 で無制限）。内部はトークンバケットで整形
* `-conns`: コネクション数プール。`-clients` と組み合わせて負荷分散
* `-clients`: 同時実行ワーカー数（goroutine）
* `-payload`: 1 リクエストのバイト数
* `-cpu-micros`: サーバ側で擬似 CPU 負荷（μs）をスピン実行
* `-stream`: 双方向ストリーミングを使う
* `-tls`: TLS 有効化（クライアント）。`-insecure-skip-verify` はデモ向け
* `-clones`: サーバがレスポンス生成時に `payload` を複製する回数（arena 計測向け）

### 出力例

```
==== Summary ====
Requests:   60000 ok, 0 errors
Duration:    30s
Throughput:  2000.0 req/s
Ingress:     1.95 MiB/s
Latency:     min 200µs  p50 600µs  p90 1.2ms  p95 1.6ms  p99 3.4ms  p99.9 6.8ms  max 10.0ms
```

## メモ

* ヒストグラムは HdrHistogram（1µs〜10s, 3 桁精度）。閾値やレンジは `cmd/client/main.go` を調整できます。
* ネットワーク／CPU バインドに依存するため、再現性のために `-qps` と `-conns/-clients` を固定して比較してください。
* 実運用では TLS 検証を有効にしてください（本例はデモ簡略化のため `-insecure-skip-verify` 既定 true）。

## Arena / Green Tea GC 比較ガイド

Go 1.25 以降で `arena`（GOEXPERIMENT `arenas`）が有効な場合、本リポジトリのサーバはアリーナを使ってレスポンスペイロードを複製し、マーシャリング直前でヒープへ退避します。通常 GC・Green Tea GC・arena の比較は下記手順で再現できます。

1. ベンチマーク実行
   ```bash
   make bench-gc                       # artifacts/bench/*.txt が生成されます
   # 直接実行する場合
   ./scripts/compare_gc.sh /tmp/bench  # 出力先を指定
   ```
2. `benchstat` で差分確認（`scripts/compare_gc.sh` が自動出力）。
3. 実行時は `GOCACHE=$(pwd)/.gocache` を指定し、CI やサンドボックスの書き込み制限を回避します。

### 実験フラグ別にサーバを起動する例

```bash
# 通常 GC
go run ./cmd/server

# Green Tea GC のみ
GOEXPERIMENT=greenteagc go run ./cmd/server

# arena のみ（Go 1.25 以降、要 GOEXPERIMENT）
GOEXPERIMENT=arenas go run ./cmd/server

# arena + Green Tea GC
GOEXPERIMENT=arenas,greenteagc go run ./cmd/server
```

### 計測 Tips

* `cmd/server/echo_bench_test.go` に Go ベンチ（`BenchmarkMaterializeResponsePayload`）を用意しています。`go test -bench=Materialize -benchmem ./cmd/server` を基準に比較します。
* 実行中に GC の挙動を確認するには `GODEBUG=gctrace=1`, `pprof`（`-pprof` フラグで起動）や `go test -trace` を組み合わせてください。
* arena 有効時は自動で `arena.NewArena()` → `defer Free()` → `runtime.KeepAlive` の安全パターンに従います。レスポンスに渡す前にヒープへコピーしているため、ダングリング参照は発生しません。

### 計測データの読み方

1. `scripts/compare_gc.sh` 実行後に生成される `artifacts/bench/results.csv` を参照すると、GC モード毎の `ns_per_op`, `allocs_per_op`, `bytes_per_op` を横並びで比較できます（列: `size_bytes`, `clones`, `mode`, ...）。繰り返し回数と計測時間は `BENCH_COUNT`（既定 5）、`BENCH_TIME`（既定 200ms）で上書き可能です。
2. ASCII グラフを描きたい場合は `artifacts/bench/size4096_clones32*.tsv` のような TSV を自作し、YouPlot で以下のように可視化します。

```bash
youplot bar -H artifacts/bench/size4096_clones32.tsv -t "ns/op size=4096 clones=32"
youplot bar -H artifacts/bench/size4096_clones32_allocs.tsv -t "allocs/op size=4096 clones=32" --xlabel "allocs/op"
```

3. 主要な読み解きポイント：Green Tea は待ち時間（ns/op）を短縮し、arena は割り当て（allocs/op）を 10→3 へ削減。`benchstat` インストール済みなら `scripts/compare_gc.sh` が差分テーブルも出力します。
