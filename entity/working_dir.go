package entity

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

type workingDirKey struct{}

// ContextWithWorkingDir carries the directory one operation call runs in. An
// in-process server runs many calls at once, so a call's directory cannot live
// in a flag variable or the process cwd; applications read it back with
// WorkingDirFromContext. The directory must be absolute and exist: a relative
// path would silently resolve against the server's own cwd.
func ContextWithWorkingDir(ctx context.Context, dir string) (context.Context, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("working directory %q must be an absolute path", dir)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("working directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("working directory %q is not a directory", dir)
	}
	return context.WithValue(ctx, workingDirKey{}, filepath.Clean(dir)), nil
}

// WorkingDirFromContext returns the call's working directory, or an empty
// string when the caller did not pin one.
func WorkingDirFromContext(ctx context.Context) string {
	dir, _ := ctx.Value(workingDirKey{}).(string)
	return dir
}
