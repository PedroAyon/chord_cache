# Chord DHT with per-node cache

A distributed file store built on the Chord protocol, where every node can cache which node owns a file
so that repeated reads skip the routing. It works as a shared file system for research data, and it
includes a benchmark that measures how much the cache (LRU or FIFO) speeds up the ring.

## Setup

You only need Docker with Docker Compose.

```sh
docker compose --profile tools build    # builds the node and CLI images
```

## Run the benchmark

```sh
./benchmark.sh
```

It takes about 10 minutes and writes two files:

| File | What it measures |
|---|---|
| `results/cache_bench.json` | **Benchmark 1.** Hit and miss rates of LRU and FIFO as isolated caches, for 10² to 10⁶ requests and capacities of 25 to 500 entries. |
| `results/chord_bench.json` | **Benchmark 2.** Average (and p50/p95/p99) read latency in a 10-node ring with no cache, with LRU and with FIFO, plus hops per read and hit rate. |

Both benchmarks replay the same requests: 1000 files of 256 KB, requested with a Zipf distribution
(s = 1.0), so that the 20 % most popular files receive about 80 % of the requests. Benchmark 2 runs on a
separate ring (Compose project `chord-bench`) that is removed at the end, so your own ring and its files
are never touched.

Every setting can be overridden with an environment variable:

```sh
NODES=20 CHORD_REQUESTS=50000 ./benchmark.sh
```

| Variable | Default | Meaning |
|---|---|---|
| `NODES` | `10` | nodes in the benchmark ring |
| `FILES` | `1000` | distinct files |
| `FILE_SIZE` | `262144` | size of every file in bytes |
| `ZIPF_S` | `1.0` | Zipf exponent (higher = more requests on the most popular files) |
| `SEED` | `13` | seed of the request sequence |
| `CACHE_REQUESTS` | `100,1000,10000,100000,1000000` | request counts of benchmark 1 |
| `CACHE_CAPACITIES` | `25,50,100,200,500` | cache capacities of benchmark 1 |
| `CHORD_REQUESTS` | `100000` | requests per cache mode in benchmark 2 |
| `CHORD_CACHE_CAPACITY` | `100` | capacity of every cache of every node in benchmark 2 |
| `CHORD_WORKERS` | `8` | requests in flight at the same time in benchmark 2 |
| `NET_DELAY` / `NET_JITTER` / `NET_RATE` / `NET_LOSS` | `0.25ms` / `0.05ms` / unlimited / `0%` | emulated LAN link: delay, jitter, bandwidth (for example `1gbit`) and packet loss of every packet a container sends |
| `KEEP_RING` | `0` | `1` leaves the benchmark ring running at the end |

## Use the ring as a file system

Start a ring (here 1 bootstrap node + 9 nodes) and check that every node joined:

```sh
docker compose up -d --scale chord-node=9
./chord ring
```

Then use the `./chord` script from any directory of your machine. It runs the CLI in a container and
mounts the current directory, so relative paths work as usual (paths outside the current directory do
not). A file is stored under its base name.

```sh
./chord upload file.txt data/           # store new files; a directory uploads every file in it
./chord update file.txt                 # replace a file that is already stored
./chord download file.txt               # save it as ./file.txt
./chord download -o copy.pdf file.txt   # save it somewhere else (-o - writes to stdout)
./chord delete file.txt                 # remove it
```

`upload` refuses to overwrite a stored file and `update` refuses to create one, so a file is never
replaced by accident. Every command reports which node owns the file and how many hops the lookup took.

```sh
./chord ring                             # nodes in ring order, key ranges, file counts, cache hit rates
./chord reset-caches                     # empty every cache (-capacity N also changes their size)
./chord download -cache none file.txt   # read without cache (or -cache fifo / -cache lru)
./chord -h                               # every command; ./chord <command> -h for its flags
```

To stop the ring, run `docker compose down`. **This deletes the stored files**, because they live inside
the containers.

## Host a ring across several machines

The Compose ring above runs on one machine. To share a ring with other people, each machine runs its own
node with `docker run`, and every node advertises its machine's IP address. All machines must be able to
reach each other directly on the node's port: the same LAN, or a VPN such as Tailscale or ZeroTier. A
node behind a NAT that the others cannot connect to cannot join.

### 1. Host the ring (first machine)

Clone the repository, build the images, and find the machine's IP address on the shared network:

```sh
docker compose --profile tools build
hostname -I        # Linux; on macOS: ipconfig getifaddr en0
```

Start the first node. With no `BOOTSTRAP_ADDR` it creates a new ring. Replace `192.168.1.10` with your
IP address:

```sh
docker run -d --name chord-node --restart unless-stopped \
  -p 7000:7000 \
  -e ADVERTISE_ADDR=192.168.1.10:7000 \
  -v chord-data:/var/lib/chord/data \
  chord-node
```

- `-p 7000:7000` publishes the node's port. Allow TCP port 7000 in the firewall.
- `ADVERTISE_ADDR` is the address the other nodes use to reach this one.
  position in the ring, so keep it the same across restarts.
- `-v chord-data:...` keeps the stored files in a Docker volume, so they survive restarts of the
  container.

Give the others your address (`192.168.1.10:7000`).

### 2. Join the ring (every other machine)

Clone the repository and build the images (same as above). Then start a node with your own IP address in
`ADVERTISE_ADDR` and the host's address in `BOOTSTRAP_ADDR`:

```sh
docker run -d --name chord-node --restart unless-stopped \
  -p 7000:7000 \
  -e ADVERTISE_ADDR=192.168.1.20:7000 \
  -e BOOTSTRAP_ADDR=192.168.1.10:7000 \
  -v chord-data:/var/lib/chord/data \
  chord-node
```

The node joins within a few seconds and takes over the files that now belong to it. To run more than one
node on the same machine, give each one its own port, name and volume, for example
`--name chord-node-2 -p 7001:7001 -e PORT=7001 -e ADVERTISE_ADDR=192.168.1.20:7001 -v chord-data-2:/var/lib/chord/data`.

### 3. Use the ring

From any machine with the repository, point the CLI at any node of the ring (for example your own) and
use the same commands as before:

```sh
export CHORD_NODE=192.168.1.20:7000      # or pass -node 192.168.1.20:7000 to each command
./chord ring                             # every machine's node should be listed
./chord upload paper.pdf
./chord download paper.pdf
```

### Stopping and restarting nodes

- **Each file is stored on one node only.** While that node is stopped, its files cannot be read, and
  they come back when it restarts with the same `ADVERTISE_ADDR` and volume. If a node leaves for good, its files are lost.
- **Restarting a node** (`docker restart chord-node`) is safe. `--restart unless-stopped` also restarts it
  after a reboot.
- **If the host's node is down**, a node that (re)starts can join through any other live node: put that
  node's address in `BOOTSTRAP_ADDR`. If every node is down, start one of them without `BOOTSTRAP_ADDR`
  first, then the others with its address.
- After a node stops, the ring needs a few seconds to route around it. Until then, `./chord ring` may
  report a connection error.
- **Stop and remove a node** with `docker rm -f chord-node`. Add `docker volume rm chord-data` to delete
  its files as well.

### Node settings

Set these in the environment of `docker compose up` (for example `CACHE_POLICY=fifo docker compose up -d`),
or with `-e` in `docker run`:

| Variable | Default | Meaning |
|---|---|---|
| `CACHE_POLICY` | `lru` | cache used by reads that do not choose one: `lru` or `fifo` |
| `CACHE_CAPACITY` | `10000` | entries per cache |
| `NET_DELAY` / `NET_JITTER` / `NET_RATE` / `NET_LOSS` | off | emulated link of every packet a node sends, for example `0.25ms` / `0.05ms` / `1gbit` / `0%` (needs `--cap-add NET_ADMIN` with `docker run`) |

Files can be up to 256 MB.
