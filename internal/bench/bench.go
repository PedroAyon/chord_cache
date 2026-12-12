// Package bench measures how the node caches improve the ring. Both benchmarks replay the
// same seeded Zipf request sequence over the synthetic files FileName(0), FileName(1), ...
package bench

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
)

func FileName(i int) string { return fmt.Sprintf("file-%05d.dat", i) }

// Workload requests Files distinct files; file i with probability proportional to 1/(i+1)^ZipfS.
type Workload struct {
	Files int     `json:"files"`
	ZipfS float64 `json:"zipf_s"`
	Seed  int64   `json:"seed"`
	// Share of the requests that go to the 20 % most popular files (the Pareto 80/20 check).
	Top20PctShare float64 `json:"top_20pct_request_share"`
}

func NewWorkload(files int, zipfS float64, seed int64) Workload {
	cdf := zipfCDF(files, zipfS)
	return Workload{Files: files, ZipfS: zipfS, Seed: seed, Top20PctShare: cdf[max(files/5, 1)-1]}
}

// Requests returns n file indices. The same seed always gives the same sequence, and a
// shorter sequence is a prefix of a longer one.
func (w Workload) Requests(n int) []int {
	cdf := zipfCDF(w.Files, w.ZipfS)
	random := rand.New(rand.NewSource(w.Seed))
	files := make([]int, n)
	for i := range files {
		files[i] = sort.SearchFloat64s(cdf, random.Float64())
	}
	return files
}

// zipfCDF returns the cumulative probability of requesting files 0..i, for every i.
func zipfCDF(files int, s float64) []float64 {
	cdf := make([]float64, files)
	sum := 0.0
	for i := range cdf {
		sum += 1 / math.Pow(float64(i+1), s)
		cdf[i] = sum
	}
	for i := range cdf {
		cdf[i] /= sum
	}
	cdf[files-1] = 1 // guard against rounding, so every draw maps to a file
	return cdf
}

func writeJSON(path string, config, results any) error {
	data, err := json.MarshalIndent(struct {
		Config  any `json:"config"`
		Results any `json:"results"`
	}{config, results}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("\nresults saved to %s\n", path)
	return nil
}
