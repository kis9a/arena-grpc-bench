#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")"/.. && pwd)
OUT_DIR=${1:-"${ROOT}/artifacts/bench"}
mkdir -p "${OUT_DIR}"

run_bench() {
  local label=$1
  shift
  local outfile="${OUT_DIR}/${label}.txt"
  echo "[compare_gc] running ${label} -> ${outfile}" >&2
  "$@" >"${outfile}"
}

COUNT=${BENCH_COUNT:-5}
BENCHTIME=${BENCH_TIME:-200ms}
BASE_CMD=(go test -run=^$ -bench=MaterializeResponsePayload -benchmem -count=${COUNT} -benchtime=${BENCHTIME} ./cmd/server)
run_bench "default" "${BASE_CMD[@]}"
run_bench "greentea" env GOEXPERIMENT=greenteagc "${BASE_CMD[@]}"
run_bench "arena" env GOEXPERIMENT=arenas "${BASE_CMD[@]}"
run_bench "arena_greentea" env GOEXPERIMENT=arenas,greenteagc "${BASE_CMD[@]}"

if command -v benchstat >/dev/null 2>&1; then
  benchstat "${OUT_DIR}/default.txt" "${OUT_DIR}/greentea.txt" >"${OUT_DIR}/bench_default_vs_greentea.txt"
  benchstat "${OUT_DIR}/default.txt" "${OUT_DIR}/arena.txt" >"${OUT_DIR}/bench_default_vs_arena.txt"
  benchstat "${OUT_DIR}/greentea.txt" "${OUT_DIR}/arena.txt" >"${OUT_DIR}/bench_greentea_vs_arena.txt"
  benchstat "${OUT_DIR}/arena.txt" "${OUT_DIR}/arena_greentea.txt" >"${OUT_DIR}/bench_arena_vs_combo.txt"
else
  cat <<'MSG' >&2
[compare_gc] benchstat が見つかりません。以下でインストールしてください:
  go install golang.org/x/perf/cmd/benchstat@latest
MSG
fi

echo "[compare_gc] 完了。結果は ${OUT_DIR} に保存しました" >&2
