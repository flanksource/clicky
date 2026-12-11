package entity

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type workingDirKey struct{}

// ContextWithWorkingDir carries the directory one operation call runs in.
// The directory must be an existing absolute path beneath or equal to rootDir.
// The application must supply rootDir and control changes to the directory tree
// because commands consume the validated directory as a pathname.
func ContextWithWorkingDir(ctx context.Context, dir, rootDir string) (context.Context, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("working directory %q must be an absolute path", dir)
	}
	if !filepath.IsAbs(rootDir) {
		return nil, fmt.Errorf("working directory root must be an absolute path")
	}
	if slices.Contains(strings.Split(filepath.ToSlash(dir), "/"), "..") {
		return nil, fmt.Errorf("working directory %q must not contain parent components", dir)
	}
	rootDir = filepath.Clean(rootDir)
	relative, err := filepath.Rel(rootDir, dir)
	if err != nil || !filepath.IsLocal(relative) {
		return nil, fmt.Errorf("working directory %q is outside the working directory root", dir)
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, fmt.Errorf("open working directory root: %w", err)
	}
	defer root.Close() //nolint:errcheck
	info, err := root.Stat(relative)
	if err != nil {
		return nil, fmt.Errorf("working directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("working directory %q is not a directory", dir)
	}
	return context.WithValue(ctx, workingDirKey{}, filepath.Join(rootDir, relative)), nil
}

// WorkingDirFromContext returns the call's working directory, or an empty
// string when the caller did not pin one.
func WorkingDirFromContext(ctx context.Context) string {
	dir, _ := ctx.Value(workingDirKey{}).(string)
	return dir
}
