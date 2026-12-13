package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// Provider holds immutable blobs beyond the lifetime of a local file.
// Namespace partitions local files and in-flight fills by the authorized
// tenant and resource kind. Only (nil,false,nil) indicates a missing key.
type Provider interface {
	Namespace(context.Context) (string, error)
	Read(context.Context, string) (io.ReadCloser, bool, error)
	Write(context.Context, string, io.Reader) error
}

var errProviderMiss = fmt.Errorf("provider miss: %w", fs.ErrNotExist)

type OpenOptions struct {
	// Load writes the source bytes when neither disk nor the provider has the key.
	// Without Load, an absent key returns fs.ErrNotExist.
	Load func(context.Context, *os.File) error
	// Validate inspects a newly filled file before writeback or publication.
	Validate func(*os.File) error
	// IsCorrupt identifies damaged provider content that Load may replace.
	// Other provider failures are always returned to the caller.
	IsCorrupt func(error) bool
}

// WithProvider returns a view over the same directory. Each fill checks
// p first, and writes validated source bytes back to p before publishing.
// Writeback is synchronous. A failed write aborts the fill and returns its error.
// Deletion and pruning evict only the local copy.
func (c Cache) WithProvider(p Provider) *Cache {
	c.provider = p
	return &c
}

func (c *Cache) filename(ctx context.Context, key string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c.provider == nil {
		return blobName("", key), nil
	}
	scope, err := c.provider.Namespace(ctx)
	if err != nil {
		return "", err
	}
	if scope == "" {
		return "", errors.New("blob provider requires a namespace")
	}
	return blobName(scope, key), nil
}

func (opts OpenOptions) validate(ctx context.Context, file *os.File) error {
	if err := ctx.Err(); err != nil || opts.Validate == nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return opts.Validate(file)
}

func (c *Cache) fillFile(ctx context.Context, key string, file *os.File, opts OpenOptions) error {
	found, err := c.readProvider(ctx, key, file)
	if found && err == nil {
		err = opts.validate(ctx, file)
		if err == nil {
			return nil
		}
	}
	if err != nil {
		if opts.IsCorrupt == nil || opts.Load == nil || !opts.IsCorrupt(err) {
			return fmt.Errorf("read blob provider: %w", err)
		}
		if err := file.Truncate(0); err != nil {
			return err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}
	if opts.Load == nil {
		return errProviderMiss
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := opts.Load(ctx, file); err != nil {
		return err
	}
	if err := opts.validate(ctx, file); err != nil || c.provider == nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if err := c.provider.Write(ctx, key, io.NewSectionReader(file, 0, info.Size())); err != nil {
		return fmt.Errorf("write blob provider: %w", err)
	}
	return nil
}

func (c *Cache) readProvider(ctx context.Context, key string, file *os.File) (bool, error) {
	if c.provider == nil {
		return false, nil
	}
	body, found, err := c.provider.Read(ctx, key)
	if err != nil {
		return false, err
	}
	if !found {
		if body != nil {
			return false, errors.Join(errors.New("unexpected reader on provider miss"), body.Close())
		}
		return false, nil
	}
	if body == nil {
		return false, errors.New("missing reader on provider hit")
	}
	_, err = io.Copy(file, body)
	return true, errors.Join(err, body.Close())
}
