package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// LocalStore stores uploaded files atomically inside a single root directory.
type LocalStore struct {
	dir string
}

// NewLocalStore creates the upload directory if needed and returns a LocalStore.
func NewLocalStore(dir string) (*LocalStore, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, err
	}
	return &LocalStore{dir: abs}, nil
}

func (s *LocalStore) safePath(key string) (string, error) {
	if key == "" || strings.ContainsAny(key, "/\\\x00") || strings.Contains(key, "..") {
		return "", errors.New("invalid storage key")
	}
	dst := filepath.Join(s.dir, key)
	if !strings.HasPrefix(dst, s.dir+string(filepath.Separator)) {
		return "", errors.New("invalid storage key")
	}
	return dst, nil
}

// Save writes r to a temporary file in the same directory and renames it atomically.
func (s *LocalStore) Save(key string, r io.Reader) error {
	dst, err := s.safePath(key)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Open returns a reader for the stored object.
func (s *LocalStore) Open(key string) (io.ReadCloser, error) {
	dst, err := s.safePath(key)
	if err != nil {
		return nil, ErrNotFound
	}
	f, err := os.Open(dst)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return f, nil
}

// Delete removes the stored object; missing files are ignored.
func (s *LocalStore) Delete(key string) error {
	if key == "" {
		return nil
	}
	dst, err := s.safePath(key)
	if err != nil {
		return err
	}
	err = os.Remove(dst)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
