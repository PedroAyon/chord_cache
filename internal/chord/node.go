package chord

import (
	"context"
	"fmt"
	"io"
	"math/big"
	"sync"
	"sync/atomic"
	"time"

	pb "chord/gen/chordpb"
)

const maxLookupHops = 256

// NodeRef identifies a node: its position on the ring and its gRPC address.
type NodeRef struct {
	ID   *big.Int
	Addr string
}

func NewNodeRef(addr string) NodeRef { return NodeRef{ID: HashID(addr), Addr: addr} }

func nodeRefFromPB(info *pb.NodeInfo) NodeRef {
	return NodeRef{ID: IDFromBytes(info.Id), Addr: info.Addr}
}

func (r NodeRef) toPB() *pb.NodeInfo { return &pb.NodeInfo{Id: IDBytes(r.ID), Addr: r.Addr} }

type Config struct {
	Addr                     string
	DataDir                  string
	DefaultCache             string // policy used by requests that do not name a cache
	CacheCapacity            int
	RPCTimeout               time.Duration
	StabilizeInterval        time.Duration
	FixFingersInterval       time.Duration
	CheckPredecessorInterval time.Duration
}

type Node struct {
	config  Config
	self    NodeRef
	storage *Storage
	peers   *ConnPool
	// One cache per policy, all with the same capacity, so that the policies can be
	// compared on the same ring at the same time. ResetCaches replaces the whole map.
	caches atomic.Pointer[map[string]*Cache]

	mu          sync.RWMutex
	predecessor *NodeRef
	fingers     [idBits]*NodeRef // fingers[i] = successor(self + 2^i); fingers[0] is the successor
	nextFinger  int
}

// NewNode returns a node that forms a ring on its own until it joins another one.
func NewNode(config Config) (*Node, error) {
	if _, ok := cachePolicies[config.DefaultCache]; !ok {
		return nil, unknownPolicyError(config.DefaultCache)
	}
	storage, err := NewStorage(config.DataDir)
	if err != nil {
		return nil, err
	}
	n := &Node{config: config, self: NewNodeRef(config.Addr), storage: storage, peers: NewConnPool()}
	n.fingers[0] = &n.self
	if err := n.ResetCaches(config.CacheCapacity); err != nil {
		return nil, err
	}
	return n, nil
}

func (n *Node) Close() { n.peers.Close() }

// ResetCaches replaces every cache with an empty one. A capacity <= 0 keeps the current one.
func (n *Node) ResetCaches(capacity int) error {
	if capacity <= 0 {
		capacity = (*n.caches.Load())[n.config.DefaultCache].capacity
	}
	caches := make(map[string]*Cache)
	for _, policy := range ListCachePolicies() {
		cache, err := NewCache(policy, capacity)
		if err != nil {
			return err
		}
		caches[policy] = cache
	}
	n.caches.Store(&caches)
	return nil
}

// selectCache returns the cache a request asked for, or nil for NoCache.
func (n *Node) selectCache(name string) (*Cache, error) {
	switch name {
	case NoCache:
		return nil, nil
	case "":
		name = n.config.DefaultCache
	}
	if cache := (*n.caches.Load())[name]; cache != nil {
		return cache, nil
	}
	return nil, unknownPolicyError(name)
}

func (n *Node) getSuccessor() NodeRef {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return *n.fingers[0]
}

func (n *Node) setSuccessor(successor NodeRef) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.fingers[0] = &successor
}

func (n *Node) getPredecessor() *NodeRef {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.predecessor
}

func (n *Node) isResponsibleFor(key *big.Int) bool {
	predecessor := n.getPredecessor()
	return predecessor == nil || inHalfOpen(key, predecessor.ID, n.self.ID)
}

// Join enters the ring of bootstrapAddr and takes over the files this node now owns.
func (n *Node) Join(ctx context.Context, bootstrapAddr string) error {
	successor, _, err := n.remoteFindSuccessor(ctx, bootstrapAddr, n.self.ID, 0)
	if err != nil {
		return fmt.Errorf("find successor via %s: %w", bootstrapAddr, err)
	}
	n.setSuccessor(successor)
	if err := n.pullFiles(ctx, successor.Addr); err != nil {
		return fmt.Errorf("transfer files from %s: %w", successor.Addr, err)
	}
	return n.remoteNotify(ctx, successor.Addr)
}

func (n *Node) pullFiles(ctx context.Context, successorAddr string) error {
	conn, err := n.peers.Conn(successorAddr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	stream, err := pb.NewRingServiceClient(conn).TransferFiles(ctx, n.self.toPB())
	if err != nil {
		return err
	}
	for {
		file, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := n.storage.WriteFile(IDFromBytes(file.KeyId), file.Data, pb.WriteMode_OVERWRITE); err != nil {
			return err
		}
	}
}

// Start runs the periodic maintenance of the Chord protocol until ctx is cancelled.
func (n *Node) Start(ctx context.Context) {
	go runEvery(ctx, n.config.StabilizeInterval, n.stabilize)
	go runEvery(ctx, n.config.FixFingersInterval, n.fixNextFinger)
	go runEvery(ctx, n.config.CheckPredecessorInterval, n.checkPredecessor)
}

func runEvery(ctx context.Context, interval time.Duration, task func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			task(ctx)
		}
	}
}

// FindSuccessor returns the node responsible for key and the number of forwards it took.
// hops is the number of forwards made before reaching this node.
func (n *Node) FindSuccessor(ctx context.Context, key *big.Int, hops int) (NodeRef, int, error) {
	if hops > maxLookupHops {
		return NodeRef{}, 0, fmt.Errorf("lookup exceeded %d hops", maxLookupHops)
	}
	successor := n.getSuccessor()
	if inHalfOpen(key, n.self.ID, successor.ID) {
		return successor, hops, nil
	}
	next := n.closestPrecedingFinger(key)
	if next.ID.Cmp(n.self.ID) == 0 {
		next = successor
	}
	owner, totalHops, err := n.remoteFindSuccessor(ctx, next.Addr, key, hops+1)
	if err != nil && next.ID.Cmp(successor.ID) != 0 {
		n.dropFinger(next)
		owner, totalHops, err = n.remoteFindSuccessor(ctx, successor.Addr, key, hops+1)
	}
	return owner, totalHops, err
}

func (n *Node) closestPrecedingFinger(key *big.Int) NodeRef {
	n.mu.RLock()
	defer n.mu.RUnlock()
	for i := idBits - 1; i >= 0; i-- {
		if finger := n.fingers[i]; finger != nil && inOpen(finger.ID, n.self.ID, key) {
			return *finger
		}
	}
	return n.self
}

func (n *Node) dropFinger(unreachable NodeRef) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for i := 1; i < idBits; i++ {
		if finger := n.fingers[i]; finger != nil && finger.ID.Cmp(unreachable.ID) == 0 {
			n.fingers[i] = nil
		}
	}
}

// stabilize adopts a node that joined between this node and its successor, then
// tells the successor about this node.
func (n *Node) stabilize(ctx context.Context) {
	successor := n.getSuccessor()
	candidate := n.getPredecessor()
	if successor.Addr != n.self.Addr {
		var err error
		if candidate, err = n.remoteGetPredecessor(ctx, successor.Addr); err != nil {
			return
		}
	}
	if candidate != nil && inOpen(candidate.ID, n.self.ID, successor.ID) {
		successor = *candidate
		n.setSuccessor(successor)
	}
	if successor.Addr != n.self.Addr {
		n.remoteNotify(ctx, successor.Addr)
	}
}

// notify handles a node that believes it is this node's predecessor.
func (n *Node) notify(candidate NodeRef) {
	if candidate.Addr == n.self.Addr {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.predecessor == nil || inOpen(candidate.ID, n.predecessor.ID, n.self.ID) {
		n.predecessor = &candidate
	}
}

// fixNextFinger refreshes one finger per call, cycling through fingers 1..idBits-1
// (finger 0, the successor, is kept up to date by stabilize).
func (n *Node) fixNextFinger(ctx context.Context) {
	n.mu.Lock()
	n.nextFinger = n.nextFinger%(idBits-1) + 1
	i := n.nextFinger
	n.mu.Unlock()

	finger, _, err := n.FindSuccessor(ctx, fingerStart(n.self.ID, i), 0)
	if err != nil {
		return
	}
	n.mu.Lock()
	n.fingers[i] = &finger
	n.mu.Unlock()
}

func (n *Node) checkPredecessor(ctx context.Context) {
	predecessor := n.getPredecessor()
	if predecessor == nil || n.remotePing(ctx, predecessor.Addr) == nil {
		return
	}
	n.mu.Lock()
	if n.predecessor == predecessor {
		n.predecessor = nil
	}
	n.mu.Unlock()
}
