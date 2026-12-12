package chord

import (
	"context"
	"errors"
	"math/big"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "chord/gen/chordpb"
)

// Server exposes a Node over gRPC: RingService to other nodes, FileService to clients.
type Server struct {
	pb.UnimplementedRingServiceServer
	pb.UnimplementedFileServiceServer
	node *Node
}

func NewGRPCServer(node *Node) *grpc.Server {
	grpcServer := grpc.NewServer(grpc.MaxRecvMsgSize(MaxMessageSize), grpc.MaxSendMsgSize(MaxMessageSize))
	server := &Server{node: node}
	pb.RegisterRingServiceServer(grpcServer, server)
	pb.RegisterFileServiceServer(grpcServer, server)
	return grpcServer
}

// toStatus turns an error into a gRPC status. Errors that already carry a status (for
// example, from a call to the owner node) keep it.
func toStatus(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrFileNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, ErrFileExists):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, ErrUnknownCachePolicy):
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	return status.Error(codes.Unavailable, err.Error())
}

// RingService

func (s *Server) FindSuccessor(ctx context.Context, req *pb.FindSuccessorRequest) (*pb.FindSuccessorResponse, error) {
	successor, hops, err := s.node.FindSuccessor(ctx, IDFromBytes(req.KeyId), int(req.Hops))
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.FindSuccessorResponse{Successor: successor.toPB(), Hops: int32(hops)}, nil
}

func (s *Server) GetPredecessor(context.Context, *pb.Empty) (*pb.NodeInfo, error) {
	if predecessor := s.node.getPredecessor(); predecessor != nil {
		return predecessor.toPB(), nil
	}
	return &pb.NodeInfo{}, nil
}

func (s *Server) Notify(_ context.Context, candidate *pb.NodeInfo) (*pb.Empty, error) {
	s.node.notify(nodeRefFromPB(candidate))
	return &pb.Empty{}, nil
}

func (s *Server) Ping(context.Context, *pb.Empty) (*pb.Empty, error) { return &pb.Empty{}, nil }

// TransferFiles hands a joining node, which becomes this node's predecessor, the files
// outside (joining node, self], then deletes them here.
func (s *Server) TransferFiles(joining *pb.NodeInfo, stream pb.RingService_TransferFilesServer) error {
	storage := s.node.storage
	keys, err := storage.Keys()
	if err != nil {
		return toStatus(err)
	}
	joiningID := IDFromBytes(joining.Id)
	var transferred []*big.Int
	for _, key := range keys {
		if inHalfOpen(key, joiningID, s.node.self.ID) {
			continue
		}
		data, err := storage.ReadFile(key)
		if err != nil {
			return toStatus(err)
		}
		if err := stream.Send(&pb.StoredFile{KeyId: IDBytes(key), Data: data}); err != nil {
			return err
		}
		transferred = append(transferred, key)
	}
	for _, key := range transferred {
		storage.DeleteFile(key)
	}
	return nil
}

func (s *Server) WriteLocal(_ context.Context, req *pb.WriteLocalRequest) (*pb.Empty, error) {
	return &pb.Empty{}, toStatus(s.node.storage.WriteFile(IDFromBytes(req.KeyId), req.Data, req.Mode))
}

func (s *Server) ReadLocal(_ context.Context, req *pb.FileKey) (*pb.ReadLocalResponse, error) {
	resp, err := s.node.readLocal(IDFromBytes(req.KeyId))
	return resp, toStatus(err)
}

func (s *Server) DeleteLocal(_ context.Context, req *pb.FileKey) (*pb.Empty, error) {
	return &pb.Empty{}, toStatus(s.node.storage.DeleteFile(IDFromBytes(req.KeyId)))
}

// FileService

func fileResponse(result FileResult, err error) (*pb.FileResponse, error) {
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.FileResponse{Owner: result.Owner.toPB(), Hops: int32(result.Hops), FromCache: result.FromCache, Data: result.Data}, nil
}

func (s *Server) CreateFile(ctx context.Context, req *pb.WriteFileRequest) (*pb.FileResponse, error) {
	return fileResponse(s.node.WriteFile(ctx, req.Name, req.Data, pb.WriteMode_CREATE_ONLY))
}

func (s *Server) UpdateFile(ctx context.Context, req *pb.WriteFileRequest) (*pb.FileResponse, error) {
	return fileResponse(s.node.WriteFile(ctx, req.Name, req.Data, pb.WriteMode_UPDATE_ONLY))
}

func (s *Server) GetFile(ctx context.Context, req *pb.GetFileRequest) (*pb.FileResponse, error) {
	return fileResponse(s.node.GetFile(ctx, req.Name, req.Cache))
}

func (s *Server) DeleteFile(ctx context.Context, req *pb.FileName) (*pb.FileResponse, error) {
	return fileResponse(s.node.DeleteFile(ctx, req.Name))
}

func (s *Server) GetNodeState(context.Context, *pb.Empty) (*pb.NodeState, error) {
	node := s.node
	keys, err := node.storage.Keys()
	if err != nil {
		return nil, toStatus(err)
	}
	state := &pb.NodeState{
		Self:         node.self.toPB(),
		Successor:    node.getSuccessor().toPB(),
		FileCount:    int64(len(keys)),
		DefaultCache: node.config.DefaultCache,
	}
	if predecessor := node.getPredecessor(); predecessor != nil {
		state.Predecessor = predecessor.toPB()
	}
	caches := *node.caches.Load()
	for _, policy := range ListCachePolicies() {
		cache := caches[policy]
		state.Caches = append(state.Caches, &pb.CacheStats{
			Policy:   policy,
			Capacity: int64(cache.capacity),
			Size:     int64(cache.store.Size()),
			Hits:     cache.hits.Load(),
			Misses:   cache.misses.Load(),
		})
	}
	return state, nil
}

func (s *Server) ResetCaches(_ context.Context, req *pb.ResetCachesRequest) (*pb.Empty, error) {
	if err := s.node.ResetCaches(int(req.Capacity)); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return &pb.Empty{}, nil
}
