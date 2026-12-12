package bench

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	pb "chord/gen/chordpb"
	"chord/internal/chord"
	"chord/internal/client"
)

type ChordBenchConfig struct {
	Workload      Workload `json:"workload"`
	Requests      int      `json:"requests_per_cache_mode"`
	CacheCapacity int      `json:"cache_capacity_per_node"`
	Workers       int      `json:"workers"`
	CacheModes    []string `json:"cache_modes"`
	Nodes         int      `json:"nodes"`
	FileSize      int      `json:"file_size_bytes"`
	Out           string   `json:"-"`
}

type ChordBenchResult struct {
	Cache        string  `json:"cache"`
	Requests     int     `json:"requests"`
	Errors       int     `json:"errors"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	P50LatencyMs float64 `json:"p50_latency_ms"`
	P95LatencyMs float64 `json:"p95_latency_ms"`
	P99LatencyMs float64 `json:"p99_latency_ms"`
	// Change of the average latency against the "none" mode; negative means faster.
	AvgLatencyChangePct float64 `json:"avg_latency_change_pct"`
	AvgHops             float64 `json:"avg_hops"`
	HitRatePct          float64 `json:"hit_rate_pct"`
}

type request struct {
	file      int
	entryNode string
	cache     string
}

type sample struct {
	ok        bool
	latency   time.Duration
	hops      int
	fromCache bool
	size      int
}

func RunChordBench(ctx context.Context, c *client.Client, config ChordBenchConfig) error {
	nodes, err := c.Ring(ctx)
	if err != nil {
		return err
	}
	config.Nodes = len(nodes)
	config.CacheModes = append([]string{chord.NoCache}, chord.ListCachePolicies()...)
	fmt.Printf("%d nodes, %d files, %d requests per cache mode, %d workers, cache capacity %d per node\n",
		config.Nodes, config.Workload.Files, config.Requests, config.Workers, config.CacheCapacity)

	// Read every file once first, so the measured requests find the files in the OS page
	// cache and the gRPC connections already open.
	fmt.Println("warm-up: reading every file once...")
	warmUp := make([]request, config.Workload.Files)
	for file := range warmUp {
		warmUp[file] = request{file: file, entryNode: nodes[file%len(nodes)].Self.Addr, cache: chord.NoCache}
	}
	for _, s := range sendAll(ctx, c, config.Workers, warmUp) {
		if !s.ok {
			return fmt.Errorf("warm-up failed: is the ring seeded with %d files?", config.Workload.Files)
		}
		config.FileSize = max(config.FileSize, s.size)
	}
	if _, err := c.ResetCaches(ctx, config.CacheCapacity); err != nil {
		return err
	}

	random := rand.New(rand.NewSource(config.Workload.Seed + 1))
	modes := config.CacheModes
	var requests []request
	for i, file := range config.Workload.Requests(config.Requests) {
		entryNode := nodes[random.Intn(len(nodes))].Self.Addr
		for k := range modes {
			requests = append(requests, request{file: file, entryNode: entryNode, cache: modes[(i+k)%len(modes)]})
		}
	}
	fmt.Printf("running %d requests (%s interleaved)...\n", len(requests), strings.Join(modes, ", "))
	samples := sendAll(ctx, c, config.Workers, requests)

	var results []ChordBenchResult
	for _, mode := range modes {
		var modeSamples []sample
		for i, r := range requests {
			if r.cache == mode {
				modeSamples = append(modeSamples, samples[i])
			}
		}
		result := summarize(mode, modeSamples)
		if len(results) > 0 {
			baseline := results[0].AvgLatencyMs
			result.AvgLatencyChangePct = 100 * (result.AvgLatencyMs - baseline) / baseline
		}
		results = append(results, result)
	}
	printChordBench(results)
	return writeJSON(config.Out, config, results)
}

func sendAll(ctx context.Context, c *client.Client, workers int, requests []request) []sample {
	samples := make([]sample, len(requests))
	client.ForEach(workers, len(requests), func(i int) { samples[i] = send(ctx, c, requests[i]) })
	return samples
}

func send(ctx context.Context, c *client.Client, r request) sample {
	node, err := c.Node(r.entryNode)
	if err != nil {
		return sample{}
	}
	start := time.Now()
	resp, err := node.GetFile(ctx, &pb.GetFileRequest{Name: FileName(r.file), Cache: r.cache})
	latency := time.Since(start)
	if err != nil {
		return sample{latency: latency}
	}
	return sample{ok: true, latency: latency, hops: int(resp.Hops), fromCache: resp.FromCache, size: len(resp.Data)}
}

func summarize(mode string, samples []sample) ChordBenchResult {
	result := ChordBenchResult{Cache: mode, Requests: len(samples)}
	var latenciesMs []float64
	hops, hits := 0, 0
	for _, s := range samples {
		if !s.ok {
			result.Errors++
			continue
		}
		latenciesMs = append(latenciesMs, float64(s.latency.Microseconds())/1000)
		hops += s.hops
		if s.fromCache {
			hits++
		}
	}
	if len(latenciesMs) == 0 {
		return result
	}
	slices.Sort(latenciesMs)
	succeeded := float64(len(latenciesMs))
	sum := 0.0
	for _, latency := range latenciesMs {
		sum += latency
	}
	result.AvgLatencyMs = sum / succeeded
	result.P50LatencyMs = percentile(latenciesMs, 50)
	result.P95LatencyMs = percentile(latenciesMs, 95)
	result.P99LatencyMs = percentile(latenciesMs, 99)
	result.AvgHops = float64(hops) / succeeded
	result.HitRatePct = 100 * float64(hits) / succeeded
	return result
}

func percentile(sorted []float64, p float64) float64 {
	return sorted[max(int(math.Ceil(p/100*float64(len(sorted))))-1, 0)]
}

func printChordBench(results []ChordBenchResult) {
	fmt.Println()
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', tabwriter.AlignRight)
	fmt.Fprintln(table, "CACHE\tAVG\tvs NONE\tP50\tP95\tP99\tAVG HOPS\tHIT RATE\tERRORS\t")
	for _, r := range results {
		fmt.Fprintf(table, "%s\t%.3f ms\t%+.1f %%\t%.3f ms\t%.3f ms\t%.3f ms\t%.2f\t%.2f %%\t%d\t\n",
			r.Cache, r.AvgLatencyMs, r.AvgLatencyChangePct, r.P50LatencyMs, r.P95LatencyMs, r.P99LatencyMs,
			r.AvgHops, r.HitRatePct, r.Errors)
	}
	table.Flush()
}
