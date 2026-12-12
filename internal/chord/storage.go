package chord

import (
	"encoding/hex"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"

	pb "chord/gen/chordpb"
)

var (
	ErrFileExists   = errors.New("file already exists")
	ErrFileNotFound = errors.New("file not found")
)

// Storage keeps the files a node owns, one per KeyID, named by the KeyID in hex.
type Storage struct {
	dir     string
	writeMu sync.Mutex // makes the existence check and the write of WriteFile atomic
}

func NewStorage(dir string) (*Storage, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Storage{dir: dir}, nil
}

func (s *Storage) path(key *big.Int) string { return filepath.Join(s.dir, IDHex(key)) }

// WriteFile replaces the file atomically (write to a temporary file, then rename),
// so a concurrent read sees either the old or the new content.
func (s *Storage) WriteFile(key *big.Int, data []byte, mode pb.WriteMode) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := os.Stat(s.path(key))
	exists := err == nil
	if mode == pb.WriteMode_CREATE_ONLY && exists {
		return ErrFileExists
	}
	if mode == pb.WriteMode_UPDATE_ONLY && !exists {
		return ErrFileNotFound
	}

	tmp, err := os.CreateTemp(s.dir, "*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), s.path(key))
}

func (s *Storage) ReadFile(key *big.Int) ([]byte, error) {
	data, err := os.ReadFile(s.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrFileNotFound
	}
	return data, err
}

func (s *Storage) DeleteFile(key *big.Int) error {
	err := os.Remove(s.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return ErrFileNotFound
	}
	return err
}

func (s *Storage) Keys() ([]*big.Int, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var keys []*big.Int
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		if raw, err := hex.DecodeString(entry.Name()); err == nil {
			keys = append(keys, IDFromBytes(raw))
		}
	}
	return keys, nil
}
