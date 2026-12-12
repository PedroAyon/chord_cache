package chord

import (
	"fmt"
	"sync"
)

type fifoCacheEntry struct {
	key, value string
	prev, next *fifoCacheEntry
}

type fifoCacheStore struct {
	mu         sync.Mutex
	capacity   int
	entries    map[string]*fifoCacheEntry
	head, tail fifoCacheEntry // sentinels
}

func NewFIFOCacheStore(capacity int) (CacheStore, error) {
	if capacity <= 0 {
		return nil, fmt.Errorf("fifo cache capacity must be positive, got %d", capacity)
	}
	s := &fifoCacheStore{capacity: capacity, entries: make(map[string]*fifoCacheEntry, capacity)}
	s.head.next = &s.tail
	s.tail.prev = &s.head
	return s, nil
}

func (s *fifoCacheStore) unlink(e *fifoCacheEntry) {
	e.prev.next = e.next
	e.next.prev = e.prev
}

func (s *fifoCacheStore) pushFront(e *fifoCacheEntry) {
	e.prev = &s.head
	e.next = s.head.next
	s.head.next.prev = e
	s.head.next = e
}

func (s *fifoCacheStore) Get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[key]
	if !ok {
		return "", false
	}
	return e.value, true
}

func (s *fifoCacheStore) Set(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[key]; ok { // updates entry
		e.value = value
		return
	}
	if len(s.entries) == s.capacity { // eviction policy
		oldest := s.tail.prev
		s.unlink(oldest)
		delete(s.entries, oldest.key)
	}
	e := &fifoCacheEntry{key: key, value: value}
	s.pushFront(e)
	s.entries[key] = e
}

func (s *fifoCacheStore) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[key]; ok {
		s.unlink(e)
		delete(s.entries, key)
	}
}

func (s *fifoCacheStore) Size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}
