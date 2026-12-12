package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"chord/internal/chord"
)

func main() {
	config := chord.Config{
		Addr:                     advertiseAddr(envOr("PORT", "7000")),
		DataDir:                  envOr("DATA_DIR", "/var/lib/chord/data"),
		DefaultCache:             envOr("CACHE_POLICY", "lru"),
		CacheCapacity:            envInt("CACHE_CAPACITY", 10000),
		RPCTimeout:               envDuration("RPC_TIMEOUT", 3*time.Second),
		StabilizeInterval:        envDuration("STABILIZE_INTERVAL", 200*time.Millisecond),
		FixFingersInterval:       envDuration("FIX_FINGERS_INTERVAL", 50*time.Millisecond),
		CheckPredecessorInterval: envDuration("CHECK_PREDECESSOR_INTERVAL", time.Second),
	}
	node, err := chord.NewNode(config)
	exitOnError("node init failed", err)
	defer node.Close()

	listener, err := net.Listen("tcp", ":"+envOr("PORT", "7000"))
	exitOnError("listen failed", err)
	grpcServer := chord.NewGRPCServer(node)
	go grpcServer.Serve(listener)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if bootstrap := os.Getenv("BOOTSTRAP_ADDR"); bootstrap != "" {
		exitOnError("join failed", joinWithRetry(ctx, node, bootstrap))
	}
	node.Start(ctx)
	<-ctx.Done()
	grpcServer.GracefulStop()
}

// joinWithRetry retries for a minute, because the bootstrap node may still be starting.
func joinWithRetry(ctx context.Context, node *chord.Node, bootstrap string) error {
	var err error
	for range 60 {
		if err = node.Join(ctx, bootstrap); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return err
}

// advertiseAddr is the address other nodes use to reach this one; its hash is the NodeID.
func advertiseAddr(port string) string {
	if addr := os.Getenv("ADVERTISE_ADDR"); addr != "" {
		return addr
	}
	interfaceAddrs, _ := net.InterfaceAddrs()
	for _, interfaceAddr := range interfaceAddrs {
		if ipNet, ok := interfaceAddr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() && ipNet.IP.To4() != nil {
			return net.JoinHostPort(ipNet.IP.String(), port)
		}
	}
	return net.JoinHostPort("127.0.0.1", port)
}

func exitOnError(message string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", message, err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if value, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return value
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if value, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return value
	}
	return fallback
}
