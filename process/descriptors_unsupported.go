//go:build !darwin && !linux

package process

import (
	"context"
	"errors"
	"fmt"
	"runtime"
)

var errNoDescriptors = fmt.Errorf("inspect open files on %s: %w", runtime.GOOS, errors.ErrUnsupported)

// Descriptors is an errors.ErrUnsupported on this platform.
func Descriptors(context.Context, ...int) (map[int][]Descriptor, error) {
	return nil, errNoDescriptors
}

// ReadDescriptors is an errors.ErrUnsupported on this platform.
func ReadDescriptors(context.Context, int) ([]Descriptor, error) { return nil, errNoDescriptors }

// OpenFileCount is an errors.ErrUnsupported on this platform.
func OpenFileCount(context.Context, int) (int, error) { return 0, errNoDescriptors }

// ListeningPorts is an errors.ErrUnsupported on this platform.
func ListeningPorts(context.Context, ...int) ([]int, error) { return nil, errNoDescriptors }

// Listeners is an errors.ErrUnsupported on this platform.
func Listeners(context.Context, int) (Search, error) { return Search{}, errNoDescriptors }

// Holders is an errors.ErrUnsupported on this platform.
func Holders(context.Context, string) (Search, error) { return Search{}, errNoDescriptors }
