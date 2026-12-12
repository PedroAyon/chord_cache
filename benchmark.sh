#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
export COMPOSE_PROJECT_NAME=chord-bench

NODES=${NODES:-10}
FILES=${FILES:-1000}
FILE_SIZE=${FILE_SIZE:-262144} # bytes, the same for every file
ZIPF_S=${ZIPF_S:-1.0}
SEED=${SEED:-13}
CACHE_REQUESTS=${CACHE_REQUESTS:-100,1000,10000,100000,1000000}
CACHE_CAPACITIES=${CACHE_CAPACITIES:-25,50,100,200,500}
CHORD_REQUESTS=${CHORD_REQUESTS:-100000}
CHORD_CACHE_CAPACITY=${CHORD_CACHE_CAPACITY:-100}
CHORD_WORKERS=${CHORD_WORKERS:-8}
export NET_DELAY=${NET_DELAY:-0.25ms}
export NET_JITTER=${NET_JITTER:-0.05ms}
export NET_RATE=${NET_RATE:-} # empty: unlimited bandwidth
export NET_LOSS=${NET_LOSS:-0%}
KEEP_RING=${KEEP_RING:-0} # 1 leaves the benchmark ring running

workload=(-files "$FILES" -zipf-s "$ZIPF_S" -seed "$SEED")
step() { printf '\n==> %s\n' "$*"; }

step "Building the images"
docker compose --profile tools build

step "Benchmark 1: LRU vs FIFO as isolated caches"
./chord cache-bench "${workload[@]}" -requests "$CACHE_REQUESTS" -capacities "$CACHE_CAPACITIES" \
  -out results/cache_bench.json

step "Starting a ring of $NODES nodes (LAN: $NET_DELAY ± $NET_JITTER, ${NET_RATE:-unlimited} bandwidth, $NET_LOSS loss)"
docker compose down --remove-orphans
[[ $KEEP_RING == 1 ]] || trap 'docker compose down' EXIT
docker compose up -d --scale chord-node=$((NODES - 1))
for attempt in $(seq 60); do
  ./chord ring 2>/dev/null | grep -q "^$NODES nodes" && break
  ((attempt < 60)) || { echo "the ring did not reach $NODES nodes in 60 s" >&2; exit 1; }
  sleep 1
done
sleep 10 # lets every node fill its finger table (one finger every 50 ms)

step "Uploading $FILES files of $FILE_SIZE bytes"
rm -rf files/bench
./chord generate -count "$FILES" -size "$FILE_SIZE" -out files/bench
./chord upload files/bench

step "Benchmark 2: read latency with no cache, LRU and FIFO"
./chord chord-bench "${workload[@]}" -requests "$CHORD_REQUESTS" -capacity "$CHORD_CACHE_CAPACITY" \
  -workers "$CHORD_WORKERS" -out results/chord_bench.json
