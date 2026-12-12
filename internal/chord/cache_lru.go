package chord

import (
	"fmt"
	"sync"
)

type lruCacheEntry struct {
	key, value string
	prev, next *lruCacheEntry
}

type lruCacheStore struct {
	mu         sync.Mutex
	capacity   int
	entries    map[string]*lruCacheEntry
	head, tail lruCacheEntry // sentinels
}

func NewLRUCacheStore(capacity int) (CacheStore, error) {
	if capacity <= 0 {
		return nil, fmt.Errorf("lru cache capacity must be positive, got %d", capacity)
	}
	s := &lruCacheStore{capacity: capacity, entries: make(map[string]*lruCacheEntry, capacity)}
	s.head.next = &s.tail
	s.tail.prev = &s.head
	return s, nil
}

func (s *lruCacheStore) unlink(e *lruCacheEntry) {
	e.prev.next = e.next
	e.next.prev = e.prev
}

func (s *lruCacheStore) pushFront(e *lruCacheEntry) {
	e.prev = &s.head
	e.next = s.head.next
	s.head.next.prev = e
	s.head.next = e
}

func (s *lruCacheStore) Get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[key]
	if !ok {
		return "", false
	}
	s.unlink(e)
	s.pushFront(e)
	return e.value, true
}

func (s *lruCacheStore) Set(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[key]; ok { // updates entry
		e.value = value
		s.unlink(e)
		s.pushFront(e)
		return
	}
	if len(s.entries) == s.capacity { // eviction policy
		leastRecent := s.tail.prev
		s.unlink(leastRecent)
		delete(s.entries, leastRecent.key)
	}
	e := &lruCacheEntry{key: key, value: value}
	s.pushFront(e)
	s.entries[key] = e
}

func (s *lruCacheStore) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[key]; ok {
		s.unlink(e)
		delete(s.entries, key)
	}
}

func (s *lruCacheStore) Size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}
