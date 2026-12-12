package chord

import (
	"context"
	"errors"
	"math/big"

	pb "chord/gen/chordpb"
)

// callPeer runs one RingService call on the node at addr, bounded by the RPC timeout.
func (n *Node) callPeer(ctx context.Context, addr string, call func(context.Context, pb.RingServiceClient) error) error {
	conn, err := n.peers.Conn(addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, n.config.RPCTimeout)
	defer cancel()
	return call(ctx, pb.NewRingServiceClient(conn))
}

func (n *Node) remoteFindSuccessor(ctx context.Context, addr string, key *big.Int, hops int) (NodeRef, int, error) {
	var resp *pb.FindSuccessorResponse
	err := n.callPeer(ctx, addr, func(ctx context.Context, peer pb.RingServiceClient) (err error) {
		resp, err = peer.FindSuccessor(ctx, &pb.FindSuccessorRequest{KeyId: IDBytes(key), Hops: int32(hops)})
		return err
	})
	if err != nil {
		return NodeRef{}, 0, err
	}
	return nodeRefFromPB(resp.Successor), int(resp.Hops), nil
}

func (n *Node) remoteGetPredecessor(ctx context.Context, addr string) (*NodeRef, error) {
	var info *pb.NodeInfo
	err := n.callPeer(ctx, addr, func(ctx context.Context, peer pb.RingServiceClient) (err error) {
		info, err = peer.GetPredecessor(ctx, &pb.Empty{})
		return err
	})
	if err != nil || info.Addr == "" {
		return nil, err
	}
	predecessor := nodeRefFromPB(info)
	return &predecessor, nil
}

func (n *Node) remoteNotify(ctx context.Context, addr string) error {
	return n.callPeer(ctx, addr, func(ctx context.Context, peer pb.RingServiceClient) error {
		_, err := peer.Notify(ctx, n.self.toPB())
		return err
	})
}

func (n *Node) remotePing(ctx context.Context, addr string) error {
	return n.callPeer(ctx, addr, func(ctx context.Context, peer pb.RingServiceClient) error {
		_, err := peer.Ping(ctx, &pb.Empty{})
		return err
	})
}

// The file calls below run locally when the owner is this node.

func (n *Node) writeFileAt(ctx context.Context, ownerAddr string, key *big.Int, data []byte, mode pb.WriteMode) error {
	if ownerAddr == n.self.Addr {
		return n.storage.WriteFile(key, data, mode)
	}
	return n.callPeer(ctx, ownerAddr, func(ctx context.Context, peer pb.RingServiceClient) error {
		_, err := peer.WriteLocal(ctx, &pb.WriteLocalRequest{KeyId: IDBytes(key), Data: data, Mode: mode})
		return err
	})
}

func (n *Node) readFileAt(ctx context.Context, ownerAddr string, key *big.Int) (*pb.ReadLocalResponse, error) {
	if ownerAddr == n.self.Addr {
		return n.readLocal(key)
	}
	var resp *pb.ReadLocalResponse
	err := n.callPeer(ctx, ownerAddr, func(ctx context.Context, peer pb.RingServiceClient) (err error) {
		resp, err = peer.ReadLocal(ctx, &pb.FileKey{KeyId: IDBytes(key)})
		return err
	})
	return resp, err
}

func (n *Node) deleteFileAt(ctx context.Context, ownerAddr string, key *big.Int) error {
	if ownerAddr == n.self.Addr {
		return n.storage.DeleteFile(key)
	}
	return n.callPeer(ctx, ownerAddr, func(ctx context.Context, peer pb.RingServiceClient) error {
		_, err := peer.DeleteLocal(ctx, &pb.FileKey{KeyId: IDBytes(key)})
		return err
	})
}

// readLocal reads a file from this node, after checking that the node still owns the key.
func (n *Node) readLocal(key *big.Int) (*pb.ReadLocalResponse, error) {
	if !n.isResponsibleFor(key) {
		return &pb.ReadLocalResponse{}, nil
	}
	data, err := n.storage.ReadFile(key)
	if errors.Is(err, ErrFileNotFound) {
		return &pb.ReadLocalResponse{Responsible: true}, nil
	}
	return &pb.ReadLocalResponse{Responsible: true, Found: err == nil, Data: data}, err
}
