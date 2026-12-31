package cache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// expirySize is the length of the header of each value file: the expiry as
// big-endian Unix nanoseconds, 0 for no expiry.
const expirySize = 8

// FS is a [Storage] that stores each value as its own file in a directory.
// File names are the SHA-256 of the key, and each file holds the expiry
// followed by the value. It suits larger values (such as memoized results with
// [GoFunc]) that should survive restarts.
//
// FS is safe for concurrent use within one process but does no
// cross-process locking: only one FS may use a directory at a time. Each file
// is replaced atomically (temp file, fsync, rename), so a crash leaves either
// the old entry or the new one.
type FS struct {
	group  singleflight.Group
	root   *os.Root
	mu     sync.Mutex
	closed bool
}

// fsEntry is a decoded value file. A zero expiresAt means no expiry.
type fsEntry struct {
	val       []byte
	expiresAt time.Time
}

var _ Storage[[]byte] = (*FS)(nil)

// NewFS opens dir (creating it if needed) as an FS store. The directory and its
// files are created for the current user only, because values may be sensitive.
// The mode of an existing directory is not changed.
func NewFS(dir string) (*FS, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &FS{root: root}, nil
}

// Close closes the directory. Calls after Close return [ErrClosed]. Close is
// idempotent.
func (f *FS) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil
	}
	f.closed = true
	return f.root.Close()
}

// Load returns the value for key, or [ErrNotExist].
func (f *FS) Load(ctx context.Context, key string) ([]byte, error) {
	f.mu.Lock()
	val, err := f.load(key)
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}

	return val.val, nil
}

// Store writes key's value. ttl <= 0 means no expiry.
func (f *FS) Store(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	f.mu.Lock()
	err := f.save(key, value, ttl)
	f.mu.Unlock()
	return err
}

// StoreOnce stores value only if key does not exist; otherwise it returns
// [ErrExists].
func (f *FS) StoreOnce(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	_, err := f.load(key)
	if err == nil {
		return ErrExists
	}
	if !errors.Is(err, ErrNotExist) {
		return err
	}

	return f.save(key, value, ttl)
}

// LoadOrStore returns the existing value for the key if present. Otherwise, it
// stores and returns the given value. The loaded result is true if the value
// was loaded, false if stored.
// Also see usecase here: https://github.com/golang/go/issues/33762#issuecomment-523757434
func (f *FS) LoadOrStore(ctx context.Context, key string, value []byte, ttl time.Duration) (curr []byte, loaded bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	v, err := f.load(key)
	if err == nil {
		return v.val, true, nil
	}

	if !errors.Is(err, ErrNotExist) {
		return nil, false, err
	}

	err = f.save(key, value, ttl)
	if err != nil {
		return nil, false, err
	}

	return value, false, nil
}

// LoadOrCreate coalesces local fills per key without holding the storage
// mutex during create. Factories may access other keys, but must not recursively
// fill the same key. A fill may outlive the first caller; see [Storage].
func (f *FS) LoadOrCreate(ctx context.Context, key string, create func(context.Context, string) ([]byte, time.Duration, error)) ([]byte, bool, error) {
	return loadOrCreate(ctx, &f.group, f, key, create)
}

// LoadAndDelete returns and deletes the value for key, or returns
// [ErrNotExist].
func (f *FS) LoadAndDelete(ctx context.Context, key string) (value []byte, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	v, err := f.load(key)
	if err != nil {
		return nil, err
	}
	err = f.delete(key)
	if err != nil {
		return nil, err
	}

	return v.val, nil
}

// CompareAndDelete deletes key only if its value equals old. It returns
// [ErrNotExist] if the key is missing or the value differs.
func (f *FS) CompareAndDelete(ctx context.Context, key string, old []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	v, err := f.load(key)
	if err != nil {
		return err
	}

	if !bytes.Equal(v.val, old) {
		return ErrNotExist
	}

	return f.delete(key)
}

// CompareAndSwap sets key to value only if its current value equals old. It
// returns [ErrNotExist] if the key is missing or the value differs.
func (f *FS) CompareAndSwap(ctx context.Context, key string, old, value []byte, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	v, err := f.load(key)
	if err != nil {
		return err
	}

	if !bytes.Equal(v.val, old) {
		return ErrNotExist
	}

	return f.save(key, value, ttl)
}

// Exists reports whether key exists and has not expired.
func (f *FS) Exists(ctx context.Context, key string) (bool, error) {
	_, err := f.Load(ctx, key)
	if errors.Is(err, ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// TTL returns the remaining time to live for key: -1 if it has no expiry, -2
// if it does not exist.
func (f *FS) TTL(ctx context.Context, key string) (time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	v, err := f.load(key)
	if errors.Is(err, ErrNotExist) {
		return -2, nil
	}
	if err != nil {
		return 0, err
	}
	if v.expiresAt.IsZero() {
		return -1, nil
	}
	return time.Until(v.expiresAt), nil
}

// Expire sets a new TTL on an existing key; ttl <= 0 deletes it. It returns
// [ErrNotExist] if the key does not exist.
func (f *FS) Expire(ctx context.Context, key string, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	v, err := f.load(key)
	if err != nil {
		return err
	}
	if ttl <= 0 {
		return f.delete(key)
	}
	return f.save(key, v.val, ttl)
}

// Delete removes keys and returns how many existed.
func (f *FS) Delete(ctx context.Context, keys ...string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var count int64
	for _, key := range keys {
		_, err := f.load(key) // removes key if it has expired
		if errors.Is(err, ErrNotExist) {
			continue
		}
		if err == nil {
			err = f.delete(key)
		}
		if err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// Size returns the number of value files, including expired ones that have
// not been read (and thus removed) yet.
func (f *FS) Size(ctx context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, ErrClosed
	}
	dir, err := f.root.Open(".")
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, entry := range entries {
		// Skip anything not written by save, such as temp files.
		if !entry.IsDir() && len(entry.Name()) == len(fileName("")) {
			count++
		}
	}
	return count, nil
}

func (f *FS) load(key string) (*fsEntry, error) {
	if f.closed {
		return nil, ErrClosed
	}
	b, err := f.root.ReadFile(fileName(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	if len(b) < expirySize {
		return nil, ErrNotExist // Not written by save; the next save replaces it.
	}

	e := &fsEntry{val: b[expirySize:]}
	if ns := binary.BigEndian.Uint64(b); ns != 0 {
		e.expiresAt = time.Unix(0, int64(ns))
		if !time.Now().Before(e.expiresAt) {
			if err := f.delete(key); err != nil {
				return nil, err
			}
			return nil, ErrNotExist
		}
	}
	return e, nil
}

func (f *FS) delete(key string) error {
	if f.closed {
		return ErrClosed
	}
	return f.root.Remove(fileName(key))
}

func (f *FS) save(key string, value []byte, ttl time.Duration) error {
	if f.closed {
		return ErrClosed
	}
	var expiresAt uint64
	if ttl > 0 {
		expiresAt = uint64(time.Now().Add(ttl).UnixNano())
	}
	b := binary.BigEndian.AppendUint64(make([]byte, 0, expirySize+len(value)), expiresAt)
	return f.writeFile(fileName(key), append(b, value...))
}

func fileName(key string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

// writeFile replaces name atomically: it writes a temp file, syncs it and
// renames it over name, so a crash never leaves a truncated entry.
func (f *FS) writeFile(name string, b []byte) (err error) {
	tmp := fmt.Sprintf(".tmp-%x", rand.Uint64())
	file, err := f.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = f.root.Remove(tmp)
		}
	}()
	_, writeErr := file.Write(b)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return f.root.Rename(tmp, name)
}
