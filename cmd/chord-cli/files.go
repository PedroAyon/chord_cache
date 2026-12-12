package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	pb "chord/gen/chordpb"
	"chord/internal/chord"
	"chord/internal/client"
)

func uploadCommand(ctx context.Context, c *client.Client, args []string) error {
	return writeFiles(ctx, c, "upload", "uploaded", args)
}

func updateCommand(ctx context.Context, c *client.Client, args []string) error {
	return writeFiles(ctx, c, "update", "updated", args)
}

// writeFiles uploads (creates) or updates the given files, several at a time.
func writeFiles(ctx context.Context, c *client.Client, command, pastTense string, args []string) error {
	flags := newFlagSet(command, "[-workers N] <path>...")
	workers := flags.Int("workers", 8, "files sent at the same time")
	flags.Parse(args)
	paths, err := expandDirectories(flags.Args())
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		flags.Usage()
		return errUsage
	}
	node, err := c.Entry()
	if err != nil {
		return err
	}
	write := node.CreateFile
	if command == "update" {
		write = node.UpdateFile
	}

	var failed, totalHops atomic.Int64
	start := time.Now()
	client.ForEach(*workers, len(paths), func(i int) {
		name := filepath.Base(paths[i])
		data, err := os.ReadFile(paths[i])
		var resp *pb.FileResponse
		if err == nil {
			resp, err = write(ctx, &pb.WriteFileRequest{Name: name, Data: data})
		}
		if err != nil {
			failed.Add(1)
			fmt.Fprintf(os.Stderr, "%s: %s\n", name, errorMessage(err))
			return
		}
		totalHops.Add(int64(resp.Hops))
		if len(paths) == 1 {
			fmt.Printf("%s %s (%s) to node %s, %d hops\n", pastTense, name, formatSize(len(data)), describeNode(resp.Owner), resp.Hops)
		}
	})

	succeeded := int64(len(paths)) - failed.Load()
	if len(paths) > 1 {
		fmt.Printf("%s %d of %d files in %s, %.2f hops on average\n", pastTense, succeeded, len(paths),
			time.Since(start).Round(time.Millisecond), float64(totalHops.Load())/float64(max(succeeded, 1)))
	}
	if failed.Load() > 0 {
		return fmt.Errorf("%d of %d files failed", failed.Load(), len(paths))
	}
	return nil
}

// expandDirectories replaces every directory by the files directly inside it.
func expandDirectories(paths []string) ([]string, error) {
	var files []string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, path)
			continue
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				files = append(files, filepath.Join(path, entry.Name()))
			}
		}
	}
	return files, nil
}

func downloadCommand(ctx context.Context, c *client.Client, args []string) error {
	flags := newFlagSet("download", "[-o path] [-cache name] <name>")
	output := flags.String("o", "", "where to save the file (default: ./<name>; - writes to stdout)")
	cache := flags.String("cache", "", "cache to use: lru, fifo or none (default: the node's CACHE_POLICY)")
	flags.Parse(args)
	if flags.NArg() != 1 {
		flags.Usage()
		return errUsage
	}
	name := flags.Arg(0)
	node, err := c.Entry()
	if err != nil {
		return err
	}
	start := time.Now()
	resp, err := node.GetFile(ctx, &pb.GetFileRequest{Name: name, Cache: *cache})
	latency := time.Since(start)
	if err != nil {
		return fmt.Errorf("%s: %s", name, errorMessage(err))
	}
	if *output == "-" {
		_, err := os.Stdout.Write(resp.Data)
		return err
	}
	path := *output
	if path == "" {
		path = filepath.Base(name)
	}
	if err := os.WriteFile(path, resp.Data, 0o644); err != nil {
		return err
	}

	route := fmt.Sprintf("%d hops", resp.Hops)
	if resp.FromCache {
		route = "cache hit"
	} else if *cache != chord.NoCache {
		route += ", cache miss"
	}
	fmt.Printf("downloaded %s (%s) from node %s to %s in %s (%s)\n",
		name, formatSize(len(resp.Data)), describeNode(resp.Owner), path, latency.Round(time.Microsecond), route)
	return nil
}

func deleteCommand(ctx context.Context, c *client.Client, args []string) error {
	flags := newFlagSet("delete", "<name>...")
	flags.Parse(args)
	if flags.NArg() == 0 {
		flags.Usage()
		return errUsage
	}
	node, err := c.Entry()
	if err != nil {
		return err
	}
	failed := 0
	for _, name := range flags.Args() {
		resp, err := node.DeleteFile(ctx, &pb.FileName{Name: name})
		if err != nil {
			failed++
			fmt.Fprintf(os.Stderr, "%s: %s\n", name, errorMessage(err))
			continue
		}
		fmt.Printf("deleted %s from node %s\n", name, describeNode(resp.Owner))
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d files could not be deleted", failed, flags.NArg())
	}
	return nil
}

func describeNode(node *pb.NodeInfo) string {
	return fmt.Sprintf("%s (%s)", chord.ShortHex(node.Id), node.Addr)
}

func formatSize(bytes int) string {
	switch {
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(bytes)/(1<<10))
	}
	return fmt.Sprintf("%d B", bytes)
}
