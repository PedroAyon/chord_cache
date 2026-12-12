package chord

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"sync/atomic"
)

type CacheStore interface {
	Get(key string) (string, bool)
	Set(key, value string)
	Delete(key string)
	Size() int
}

type Cache struct {
	store        CacheStore
	capacity     int
	hits, misses atomic.Int64
}

var cachePolicies = map[string]func(capacity int) (CacheStore, error){
	"lru":  NewLRUCacheStore,
	"fifo": NewFIFOCacheStore,
}

// NoCache is the cache name that makes GetFile skip caching.
const NoCache = "none"

func ListCachePolicies() []string { return slices.Sorted(maps.Keys(cachePolicies)) }

var ErrUnknownCachePolicy = errors.New("unknown cache policy")

func unknownPolicyError(policy string) error {
	return fmt.Errorf("%w %q (valid: %s)", ErrUnknownCachePolicy, policy, strings.Join(ListCachePolicies(), ", "))
}

func NewCacheStore(policy string, capacity int) (CacheStore, error) {
	newStore, ok := cachePolicies[policy]
	if !ok {
		return nil, unknownPolicyError(policy)
	}
	return newStore(capacity)
}

func NewCache(policy string, capacity int) (*Cache, error) {
	store, err := NewCacheStore(policy, capacity)
	if err != nil {
		return nil, err
	}
	return &Cache{store: store, capacity: capacity}, nil
}

func (c *Cache) Get(key *big.Int) (string, bool) { return c.store.Get(string(IDBytes(key))) }

func (c *Cache) Set(key *big.Int, ownerAddr string) { c.store.Set(string(IDBytes(key)), ownerAddr) }

func (c *Cache) Delete(key *big.Int) { c.store.Delete(string(IDBytes(key))) }
