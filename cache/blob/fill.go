package blob

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
)

type fill struct {
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	waiters   int
	published bool
	err       error
}

var fills = struct {
	sync.Mutex
	byPath map[string]*fill
}{byPath: make(map[string]*fill)}

func startFill(ctx context.Context, path string, canLoad bool) (*fill, bool) {
	fills.Lock()
	defer fills.Unlock()
	if running := fills.byPath[path]; running != nil {
		running.waiters++
		return running, false
	}
	if !canLoad {
		return nil, false
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	pending := &fill{ctx: ctx, cancel: cancel, done: make(chan struct{}), waiters: 1}
	fills.byPath[path] = pending
	return pending, true
}

func (f *fill) leave(path string) {
	fills.Lock()
	defer fills.Unlock()
	if fills.byPath[path] == f {
		f.waiters--
		if f.waiters == 0 {
			f.finishLocked(path, false, context.Canceled)
		}
	}
}

func (f *fill) finishLocked(path string, published bool, err error) {
	if fills.byPath[path] != f {
		return
	}
	delete(fills.byPath, path)
	f.published, f.err = published, err
	f.cancel()
	close(f.done)
}

func (c *Cache) runFill(pending *fill, path, name string, load func(context.Context, *os.File) error) {
	var published bool
	err := errors.New("blob loader exited before returning")
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("blob loader panicked: %v", recovered)
		}
		fills.Lock()
		defer fills.Unlock()
		pending.finishLocked(path, published, err)
	}()
	published, err = c.populate(pending, name, load)
}

func (c *Cache) populate(pending *fill, name string, load func(context.Context, *os.File) error) (_ bool, err error) {
	if err := pending.ctx.Err(); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	if exists, err := hasEntry(root, name); err != nil || exists {
		return false, err
	}
	temp := ".fill-" + rand.Text()
	file, err := root.OpenFile(temp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, err
	}
	defer func() {
		if cleanup := root.Remove(temp); cleanup != nil && !errors.Is(cleanup, fs.ErrNotExist) {
			err = errors.Join(err, cleanup)
		}
	}()
	defer file.Close()
	if err := load(pending.ctx, file); err != nil {
		return false, err
	}
	if err := pending.ctx.Err(); err != nil {
		return false, err
	}
	if err := file.Chmod(0o600); err != nil {
		return false, err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return false, err
	}
	fills.Lock()
	defer fills.Unlock()
	if err := pending.ctx.Err(); err != nil {
		return false, err
	}
	if exists, err := hasEntry(root, name); err != nil || exists {
		return false, err
	}
	return true, root.Rename(temp, name)
}

func hasEntry(root *os.Root, name string) (bool, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !privateFile(info) {
		return false, fmt.Errorf("blob cache entry %q is not a private regular file", name)
	}
	return true, nil
}
