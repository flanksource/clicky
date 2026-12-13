// Package blob caches immutable artifacts on disk. Callers should include
// the artifact version in each key and close the files returned by Open.
package blob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Cache stores and serves files from one local directory.
type Cache struct {
	dir      string
	provider Provider
}

// New opens or creates dir. Cache directories must not be writable by other
// users. Cache data is stored in files with owner-only permissions.
func New(dir string) (*Cache, error) {
	if dir == "" {
		return nil, fmt.Errorf("blob cache requires a directory")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("blob cache directory %q must be private to its writer", dir)
	}
	return &Cache{dir: dir}, nil
}

// Open returns an independent read-only handle. The bool reports a local
// hit, including a concurrent fill completed by another caller. A miss
// reads from the provider, then the source. Close the file after use.
func (c *Cache) Open(ctx context.Context, key string, opts OpenOptions) (*os.File, bool, error) {
	name, err := c.filename(ctx, key)
	if err != nil {
		return nil, false, err
	}
	file, err := c.open(name)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return file, err == nil, err
	}
	for {
		file, hit, err := c.fillAndOpen(ctx, name, key, opts)
		if opts.Load == nil || !errors.Is(err, errProviderMiss) {
			return file, hit, err
		}
		// The shared fill had no source loader. This caller can populate the miss.
	}
}

func (c *Cache) fillAndOpen(ctx context.Context, name, key string, opts OpenOptions) (*os.File, bool, error) {
	path := filepath.Join(c.dir, name)
	pending, owner := startFill(ctx, path, opts.Load != nil || c.provider != nil)
	if pending == nil {
		return nil, false, fs.ErrNotExist
	}
	defer pending.leave(path)
	if owner {
		go c.runFill(pending, path, name, func(ctx context.Context, file *os.File) error { return c.fillFile(ctx, key, file, opts) })
	}
	select {
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case <-pending.done:
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if pending.err != nil {
			return nil, false, pending.err
		}
		file, err := c.open(name)
		return file, err == nil && (!owner || !pending.published), err
	}
}

func (c *Cache) open(name string) (*os.File, error) {
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !privateFile(info) {
		return nil, fmt.Errorf("blob cache entry %q is not a private regular file", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	got, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !privateFile(got) || !os.SameFile(info, got) {
		file.Close()
		return nil, fmt.Errorf("blob cache entry %q changed while opening", name)
	}
	return file, nil
}

func privateFile(info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode().Perm()&0o077 == 0
}

// Delete removes key. Pass an open File previously returned by Open to
// remove only that version. Nil also invalidates an in-flight fill.
func (c *Cache) Delete(ctx context.Context, key string, file *os.File) error {
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	name, err := c.filename(ctx, key)
	if err != nil {
		return err
	}
	fills.Lock()
	defer fills.Unlock()
	if file != nil {
		want, err := file.Stat()
		if err != nil {
			return err
		}
		current, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !os.SameFile(want, current) {
			return err
		}
	}
	if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if file == nil {
		path := filepath.Join(c.dir, name)
		if pending := fills.byPath[path]; pending != nil {
			pending.finishLocked(path, false, fs.ErrNotExist)
		}
	}
	return nil
}

// Prune removes completed cache files modified before cutoff. Readers with
// open handles may finish, and fills and unrelated files are left alone.
func (c *Cache) Prune(ctx context.Context, cutoff time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := dir.ReadDir(128)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			hash, ok := strings.CutSuffix(entry.Name(), ".blob")
			if ok && len(hash) == sha256.Size*2 && !strings.ContainsFunc(hash, notHex) {
				if err := pruneEntry(root, entry.Name(), cutoff); err != nil {
					return err
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

func pruneEntry(root *os.Root, name string, before time.Time) error {
	fills.Lock()
	defer fills.Unlock()
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() && info.ModTime().Before(before) {
		err = root.Remove(name)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func notHex(c rune) bool { return (c < '0' || c > '9') && (c < 'a' || c > 'f') }

func blobName(namespace, key string) string {
	hash := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s", len(namespace), namespace, key)))
	return hex.EncodeToString(hash[:]) + ".blob"
}
