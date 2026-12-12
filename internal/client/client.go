package client

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	pb "chord/gen/chordpb"
	"chord/internal/chord"
)

// Client sends FileService calls to the ring's nodes, reusing one connection per node.
type Client struct {
	EntryNode string // address that receives requests unless another node is named
	conns     *chord.ConnPool
}

func New(entryNode string) *Client { return &Client{EntryNode: entryNode, conns: chord.NewConnPool()} }

func (c *Client) Close() { c.conns.Close() }

func (c *Client) Node(addr string) (pb.FileServiceClient, error) {
	conn, err := c.conns.Conn(addr)
	if err != nil {
		return nil, err
	}
	return pb.NewFileServiceClient(conn), nil
}

func (c *Client) Entry() (pb.FileServiceClient, error) { return c.Node(c.EntryNode) }

// Ring follows successor pointers from the entry node and returns every node's state,
// sorted by NodeID.
func (c *Client) Ring(ctx context.Context) ([]*pb.NodeState, error) {
	var nodes []*pb.NodeState
	visited := map[string]bool{}
	for addr := c.EntryNode; ; {
		node, err := c.Node(addr)
		if err != nil {
			return nil, err
		}
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		state, err := node.GetNodeState(callCtx, &pb.Empty{})
		cancel()
		if err != nil {
			return nil, fmt.Errorf("node %s: %w", addr, err)
		}
		// The entry address may be a DNS name, so compare the node's own address.
		if visited[state.Self.Addr] {
			break
		}
		visited[state.Self.Addr] = true
		nodes = append(nodes, state)
		addr = state.Successor.Addr
	}
	slices.SortFunc(nodes, func(a, b *pb.NodeState) int { return bytes.Compare(a.Self.Id, b.Self.Id) })
	return nodes, nil
}

// ResetCaches empties every cache of every node. A capacity <= 0 keeps the current one.
func (c *Client) ResetCaches(ctx context.Context, capacity int) (int, error) {
	nodes, err := c.Ring(ctx)
	if err != nil {
		return 0, err
	}
	for _, state := range nodes {
		node, err := c.Node(state.Self.Addr)
		if err != nil {
			return 0, err
		}
		if _, err := node.ResetCaches(ctx, &pb.ResetCachesRequest{Capacity: int32(capacity)}); err != nil {
			return 0, fmt.Errorf("reset caches on %s: %w", state.Self.Addr, err)
		}
	}
	return len(nodes), nil
}

// ForEach calls work(i) for every i in [0, n) from a fixed number of workers. Indices are
// handed out in order, so the order of the calls is kept as far as the concurrency allows.
func ForEach(workers, n int, work func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := int(next.Add(1) - 1); i < n; i = int(next.Add(1) - 1) {
				work(i)
			}
		})
	}
	wg.Wait()
}
