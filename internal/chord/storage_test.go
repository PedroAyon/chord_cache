package chord

import (
	"errors"
	"testing"

	pb "chord/gen/chordpb"
)

func TestStorageWriteModes(t *testing.T) {
	storage, err := NewStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := HashID("notes.txt")

	if err := storage.WriteFile(key, []byte("v1"), pb.WriteMode_UPDATE_ONLY); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("update of a missing file: got %v, want ErrFileNotFound", err)
	}
	if err := storage.WriteFile(key, []byte("v1"), pb.WriteMode_CREATE_ONLY); err != nil {
		t.Fatal(err)
	}
	if err := storage.WriteFile(key, []byte("v2"), pb.WriteMode_CREATE_ONLY); !errors.Is(err, ErrFileExists) {
		t.Fatalf("second create: got %v, want ErrFileExists", err)
	}
	if err := storage.WriteFile(key, []byte("v2"), pb.WriteMode_UPDATE_ONLY); err != nil {
		t.Fatal(err)
	}
	if data, err := storage.ReadFile(key); err != nil || string(data) != "v2" {
		t.Fatalf("ReadFile = %q, %v; want v2", data, err)
	}
	if keys, _ := storage.Keys(); len(keys) != 1 || keys[0].Cmp(key) != 0 {
		t.Fatalf("Keys() = %v, want only the file's key", keys)
	}

	if err := storage.DeleteFile(key); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.ReadFile(key); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("read after delete: got %v, want ErrFileNotFound", err)
	}
	if err := storage.DeleteFile(key); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("second delete: got %v, want ErrFileNotFound", err)
	}
}
