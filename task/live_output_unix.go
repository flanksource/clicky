//go:build !windows

package task

import (
	"fmt"
	"math"
	"os"

	"github.com/creack/pty"
	"golang.org/x/term"
)

// openStreamPair returns a pseudo-terminal rather than a pipe: colour, width and
// default-format detection all ask whether stdout or stderr is a terminal, and
// the answer must not change while tasks run. Raw mode passes bytes unaltered.
func openStreamPair() (output, input *os.File, err error) {
	output, input, err = pty.Open()
	if err != nil {
		return nil, nil, fmt.Errorf("open pseudo-terminal: %w", err)
	}
	if _, err := term.MakeRaw(int(input.Fd())); err != nil {
		return nil, nil, fmt.Errorf("set pseudo-terminal to raw mode: %w", err)
	}
	return output, input, nil
}

func resizeStream(input *os.File, size viewport) {
	_ = pty.Setsize(input, &pty.Winsize{
		Rows: ptyDimension(size.height),
		Cols: ptyDimension(size.width),
	})
}

func ptyDimension(n int) uint16 {
	if n < 0 {
		return 0
	}
	if n > math.MaxUint16 {
		return math.MaxUint16
	}
	return uint16(n)
}
