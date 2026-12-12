// chord-cli is the client of the ring. Run it through the ./chord script, which starts it
// in a container on the cluster network with the current directory mounted.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"google.golang.org/grpc/status"

	"chord/internal/client"
)

const usage = `Usage: ./chord [-node host:port] <command> [flags] [args]

Files (a file is stored under the base name of its local path):
  upload [-workers N] <path>...            store new files; a directory uploads every file in it
  update [-workers N] <path>...            replace files that are already stored
  download [-o path] [-cache name] <name>  fetch a file into ./<name> (-o - writes to stdout)
  delete <name>...                         remove files

Cluster:
  ring                                     nodes in ring order: key ranges, file counts, cache stats
  reset-caches [-capacity N]               empty every cache on every node

Benchmarks (benchmark.sh runs them all):
  generate [flags]                         create the synthetic files file-00000.dat, ...
  cache-bench [flags]                      benchmark 1: LRU vs FIFO hit rates, no ring needed
  chord-bench [flags]                      benchmark 2: read latency with no cache, LRU and FIFO

Run "./chord <command> -h" to see the flags of a command.

Global flags:
`

type command func(ctx context.Context, c *client.Client, args []string) error

var commands = map[string]command{
	"upload":       uploadCommand,
	"update":       updateCommand,
	"download":     downloadCommand,
	"delete":       deleteCommand,
	"ring":         ringCommand,
	"reset-caches": resetCachesCommand,
	"generate":     generateCommand,
	"cache-bench":  cacheBenchCommand,
	"chord-bench":  chordBenchCommand,
}

var errUsage = errors.New("invalid arguments")

func main() {
	entryNode := flag.String("node", envOr("CHORD_NODE", "localhost:7000"), "address of any node of the ring")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage); flag.PrintDefaults() }
	flag.Parse()
	run, ok := commands[flag.Arg(0)]
	if !ok {
		flag.Usage()
		os.Exit(2)
	}
	c := client.New(*entryNode)
	err := run(context.Background(), c, flag.Args()[1:])
	c.Close()
	if errors.Is(err, errUsage) {
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", errorMessage(err))
		os.Exit(1)
	}
}

// newFlagSet returns the flags of a command; its usage line lists the positional arguments.
func newFlagSet(name, arguments string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ExitOnError)
	flags.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: ./chord %s %s\n", name, arguments)
		flags.PrintDefaults()
	}
	return flags
}

// errorMessage drops the "rpc error: code = ... desc =" prefix of errors from the ring.
func errorMessage(err error) string {
	if s, ok := status.FromError(err); ok {
		return s.Message()
	}
	return err.Error()
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
