package chord

import (
	"errors"
	"testing"
)

func newTestStore(t *testing.T, policy string, capacity int) CacheStore {
	t.Helper()
	store, err := NewCacheStore(policy, capacity)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func expectGet(t *testing.T, store CacheStore, key, want string, wantFound bool) {
	t.Helper()
	got, found := store.Get(key)
	if found != wantFound || got != want {
		t.Fatalf("Get(%q) = %q, %v; want %q, %v", key, got, found, want, wantFound)
	}
}

// Both policies see a, b, read of a, c with room for 2: LRU keeps the read a, FIFO evicts it.
func TestEvictionOrder(t *testing.T) {
	for policy, evicted := range map[string]string{"lru": "b", "fifo": "a"} {
		store := newTestStore(t, policy, 2)
		store.Set("a", "1")
		store.Set("b", "2")
		store.Get("a")
		store.Set("c", "3")
		expectGet(t, store, evicted, "", false)
		expectGet(t, store, "c", "3", true)
		if store.Size() != 2 {
			t.Fatalf("%s: Size() = %d, want 2", policy, store.Size())
		}
	}
}

// Updating a: LRU treats it as a use and keeps it, FIFO keeps its original position.
func TestUpdateExistingKey(t *testing.T) {
	for policy, evicted := range map[string]string{"lru": "b", "fifo": "a"} {
		store := newTestStore(t, policy, 2)
		store.Set("a", "1")
		store.Set("b", "2")
		store.Set("a", "10")
		store.Set("c", "3")
		expectGet(t, store, evicted, "", false)
		if policy == "lru" {
			expectGet(t, store, "a", "10", true)
		}
	}
}

func TestDelete(t *testing.T) {
	for _, policy := range ListCachePolicies() {
		store := newTestStore(t, policy, 3)
		store.Set("a", "1")
		store.Set("b", "2")
		store.Delete("a")
		store.Delete("missing")
		expectGet(t, store, "a", "", false)
		expectGet(t, store, "b", "2", true)
		if store.Size() != 1 {
			t.Fatalf("%s: Size() = %d, want 1", policy, store.Size())
		}
	}
}

func TestInvalidStores(t *testing.T) {
	for _, policy := range ListCachePolicies() {
		if _, err := NewCacheStore(policy, 0); err == nil {
			t.Errorf("%s: expected an error for capacity 0", policy)
		}
	}
	if _, err := NewCacheStore("random", 10); !errors.Is(err, ErrUnknownCachePolicy) {
		t.Errorf("expected ErrUnknownCachePolicy, got %v", err)
	}
}
