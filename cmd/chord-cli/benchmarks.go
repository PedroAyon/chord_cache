package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"chord/internal/bench"
	"chord/internal/client"
)

func generateCommand(_ context.Context, _ *client.Client, args []string) error {
	flags := newFlagSet("generate", "")
	count := flags.Int("count", 1000, "number of files")
	size := flags.Int("size", 256*1024, "size of every file in bytes")
	seed := flags.Int64("seed", 1, "seed of the random content")
	outDir := flags.String("out", "files", "output directory")
	flags.Parse(args)
	if *count < 1 || *size < 1 {
		return fmt.Errorf("-count and -size must be positive")
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}
	random := rand.New(rand.NewSource(*seed))
	content := make([]byte, *size)
	for i := range *count {
		random.Read(content)
		if err := os.WriteFile(filepath.Join(*outDir, bench.FileName(i)), content, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("generated %d files of %s in %s\n", *count, formatSize(*size), *outDir)
	return nil
}

// workloadFlags adds the flags of the request sequence that both benchmarks share.
func workloadFlags(flags *flag.FlagSet) func() (bench.Workload, error) {
	files := flags.Int("files", 1000, "number of distinct files (file-00000.dat, ...)")
	zipfS := flags.Float64("zipf-s", 1.0, "Zipf exponent: file i is requested with probability ~ 1/(i+1)^s")
	seed := flags.Int64("seed", 1, "seed of the request sequence")
	return func() (bench.Workload, error) {
		if *files < 1 || *zipfS <= 0 {
			return bench.Workload{}, fmt.Errorf("need -files >= 1 and -zipf-s > 0")
		}
		return bench.NewWorkload(*files, *zipfS, *seed), nil
	}
}

func cacheBenchCommand(_ context.Context, _ *client.Client, args []string) error {
	flags := newFlagSet("cache-bench", "")
	workload := workloadFlags(flags)
	requests := flags.String("requests", "100,1000,10000,100000,1000000", "comma-separated request counts")
	capacities := flags.String("capacities", "25,50,100,200,500", "comma-separated cache capacities (entries)")
	config := bench.CacheBenchConfig{}
	flags.StringVar(&config.Out, "out", "results/cache_bench.json", "results file")
	flags.Parse(args)
	var err error
	if config.Workload, err = workload(); err != nil {
		return err
	}
	if config.Requests, err = parseIntList("requests", *requests); err != nil {
		return err
	}
	if config.Capacities, err = parseIntList("capacities", *capacities); err != nil {
		return err
	}
	return bench.RunCacheBench(config)
}

func chordBenchCommand(ctx context.Context, c *client.Client, args []string) error {
	flags := newFlagSet("chord-bench", "")
	workload := workloadFlags(flags)
	config := bench.ChordBenchConfig{}
	flags.IntVar(&config.Requests, "requests", 100000, "requests per cache mode")
	flags.IntVar(&config.CacheCapacity, "capacity", 100, "capacity of every cache of every node (entries)")
	flags.IntVar(&config.Workers, "workers", 8, "requests in flight at the same time")
	flags.StringVar(&config.Out, "out", "results/chord_bench.json", "results file")
	flags.Parse(args)
	var err error
	if config.Workload, err = workload(); err != nil {
		return err
	}
	if config.Requests < 1 || config.CacheCapacity < 1 || config.Workers < 1 {
		return fmt.Errorf("-requests, -capacity and -workers must be positive")
	}
	return bench.RunChordBench(ctx, c, config)
}

func parseIntList(flagName, list string) ([]int, error) {
	var values []int
	for _, field := range strings.Split(list, ",") {
		value, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil || value < 1 {
			return nil, fmt.Errorf("invalid value %q in -%s", field, flagName)
		}
		values = append(values, value)
	}
	return values, nil
}
