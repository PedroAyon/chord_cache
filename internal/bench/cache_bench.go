package bench

import (
	"fmt"
	"os"
	"slices"
	"text/tabwriter"

	"chord/internal/chord"
)

// CacheBenchConfig drives benchmark 1: the cache policies as isolated components.
type CacheBenchConfig struct {
	Workload   Workload `json:"workload"`
	Requests   []int    `json:"requests"`
	Capacities []int    `json:"capacities"`
	Policies   []string `json:"policies"`
	Out        string   `json:"-"`
}

type CacheBenchResult struct {
	Policy      string  `json:"policy"`
	Capacity    int     `json:"capacity"`
	Requests    int     `json:"requests"`
	Hits        int     `json:"hits"`
	Misses      int     `json:"misses"`
	HitRatePct  float64 `json:"hit_rate_pct"`
	MissRatePct float64 `json:"miss_rate_pct"`
}

// RunCacheBench replays the first n requests of the workload against every policy and
// capacity, the way GetFile uses a cache: look the key up, and store the owner on a miss.
func RunCacheBench(config CacheBenchConfig) error {
	config.Policies = chord.ListCachePolicies()
	keys := make([]string, config.Workload.Files)
	for i := range keys {
		keys[i] = string(chord.IDBytes(chord.HashID(FileName(i))))
	}
	sequence := config.Workload.Requests(slices.Max(config.Requests))

	var results []CacheBenchResult
	for _, requests := range config.Requests {
		for _, capacity := range config.Capacities {
			for _, policy := range config.Policies {
				result, err := replay(policy, capacity, keys, sequence[:requests])
				if err != nil {
					return err
				}
				results = append(results, result)
			}
		}
	}
	printCacheBench(config.Workload, results)
	return writeJSON(config.Out, config, results)
}

func replay(policy string, capacity int, keys []string, sequence []int) (CacheBenchResult, error) {
	store, err := chord.NewCacheStore(policy, capacity)
	if err != nil {
		return CacheBenchResult{}, err
	}
	hits := 0
	for _, file := range sequence {
		if _, found := store.Get(keys[file]); found {
			hits++
		} else {
			store.Set(keys[file], "owner")
		}
	}
	requests := len(sequence)
	return CacheBenchResult{
		Policy:      policy,
		Capacity:    capacity,
		Requests:    requests,
		Hits:        hits,
		Misses:      requests - hits,
		HitRatePct:  100 * float64(hits) / float64(requests),
		MissRatePct: 100 * float64(requests-hits) / float64(requests),
	}, nil
}

func printCacheBench(workload Workload, results []CacheBenchResult) {
	fmt.Printf("%d files, Zipf s=%.2f (the top 20%% of files get %.1f%% of the requests)\n\n",
		workload.Files, workload.ZipfS, 100*workload.Top20PctShare)
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', tabwriter.AlignRight)
	fmt.Fprintln(table, "REQUESTS\tCAPACITY\tPOLICY\tHITS\tMISSES\tHIT RATE\tMISS RATE\t")
	for _, r := range results {
		fmt.Fprintf(table, "%d\t%d\t%s\t%d\t%d\t%.2f %%\t%.2f %%\t\n",
			r.Requests, r.Capacity, r.Policy, r.Hits, r.Misses, r.HitRatePct, r.MissRatePct)
	}
	table.Flush()
}
