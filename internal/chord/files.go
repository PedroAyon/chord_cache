package chord

import (
	"context"
	"errors"

	pb "chord/gen/chordpb"
)

var errRingUnstable = errors.New("the node found by the lookup does not own the key yet; the ring is still stabilizing")

// FileResult describes where a file operation was served.
type FileResult struct {
	Owner     NodeRef
	Hops      int  // overlay forwards of the lookup; 0 on a cache hit
	FromCache bool // the owner came from the cache, so the lookup was skipped
	Data      []byte
}

// GetFile reads a file. With a cache, a cached owner replaces the O(log N) lookup; if that
// owner no longer owns the key, the entry is dropped and the key is looked up again.
func (n *Node) GetFile(ctx context.Context, name, cacheName string) (FileResult, error) {
	key := HashID(name)
	cache, err := n.selectCache(cacheName)
	if err != nil {
		return FileResult{}, err
	}
	if cache != nil {
		if ownerAddr, ok := cache.Get(key); ok {
			resp, err := n.readFileAt(ctx, ownerAddr, key)
			if err == nil && resp.Responsible {
				cache.hits.Add(1)
				return readResult(FileResult{Owner: NewNodeRef(ownerAddr), FromCache: true}, resp)
			}
			cache.Delete(key)
		}
		cache.misses.Add(1)
	}

	owner, hops, err := n.FindSuccessor(ctx, key, 0)
	if err != nil {
		return FileResult{}, err
	}
	resp, err := n.readFileAt(ctx, owner.Addr, key)
	if err != nil {
		return FileResult{}, err
	}
	if !resp.Responsible {
		return FileResult{}, errRingUnstable
	}
	if cache != nil {
		cache.Set(key, owner.Addr)
	}
	return readResult(FileResult{Owner: owner, Hops: hops}, resp)
}

func readResult(result FileResult, resp *pb.ReadLocalResponse) (FileResult, error) {
	if !resp.Found {
		return result, ErrFileNotFound
	}
	result.Data = resp.Data
	return result, nil
}

// WriteFile creates or updates a file on its owner, depending on mode. Writes never use
// the cache: the owner is always looked up.
func (n *Node) WriteFile(ctx context.Context, name string, data []byte, mode pb.WriteMode) (FileResult, error) {
	key := HashID(name)
	owner, hops, err := n.FindSuccessor(ctx, key, 0)
	if err != nil {
		return FileResult{}, err
	}
	return FileResult{Owner: owner, Hops: hops}, n.writeFileAt(ctx, owner.Addr, key, data, mode)
}

func (n *Node) DeleteFile(ctx context.Context, name string) (FileResult, error) {
	key := HashID(name)
	owner, hops, err := n.FindSuccessor(ctx, key, 0)
	if err != nil {
		return FileResult{}, err
	}
	return FileResult{Owner: owner, Hops: hops}, n.deleteFileAt(ctx, owner.Addr, key)
}
