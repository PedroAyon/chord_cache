package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"chord/internal/chord"
	"chord/internal/client"
)

func ringCommand(ctx context.Context, c *client.Client, args []string) error {
	newFlagSet("ring", "").Parse(args)
	nodes, err := c.Ring(ctx)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprint(table, "#\tNODE\tADDRESS\tKEY RANGE\tFILES")
	for _, cache := range nodes[0].Caches {
		policy := strings.ToUpper(cache.Policy)
		fmt.Fprintf(table, "\t%s HIT RATE\t%s ENTRIES", policy, policy)
	}
	fmt.Fprintln(table)

	totalFiles := int64(0)
	for i, node := range nodes {
		predecessor := "?"
		if node.Predecessor != nil {
			predecessor = chord.ShortHex(node.Predecessor.Id)
		}
		self := chord.ShortHex(node.Self.Id)
		fmt.Fprintf(table, "%d\t%s\t%s\t(%s, %s]\t%d", i+1, self, node.Self.Addr, predecessor, self, node.FileCount)
		for _, cache := range node.Caches {
			hitRate := "-"
			if lookups := cache.Hits + cache.Misses; lookups > 0 {
				hitRate = fmt.Sprintf("%.1f%% of %d", 100*float64(cache.Hits)/float64(lookups), lookups)
			}
			fmt.Fprintf(table, "\t%s\t%d", hitRate, cache.Size)
		}
		fmt.Fprintln(table)
		totalFiles += node.FileCount
	}
	table.Flush()
	fmt.Printf("\n%d nodes, %d files stored; caches hold up to %d entries per policy, default policy %s\n",
		len(nodes), totalFiles, nodes[0].Caches[0].Capacity, nodes[0].DefaultCache)
	return nil
}

func resetCachesCommand(ctx context.Context, c *client.Client, args []string) error {
	flags := newFlagSet("reset-caches", "")
	capacity := flags.Int("capacity", 0, "new capacity of every cache (default: keep the current one)")
	flags.Parse(args)
	nodes, err := c.ResetCaches(ctx, *capacity)
	if err != nil {
		return err
	}
	fmt.Printf("reset the caches of %d nodes\n", nodes)
	return nil
}
