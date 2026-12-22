package task

import "os"

// openStreamPair returns a pipe: Windows has no pseudo-terminal that can stand
// in for os.Stdout, so output printed while tasks run is detected as redirected.
func openStreamPair() (output, input *os.File, err error) {
	return os.Pipe()
}

func resizeStream(*os.File, viewport) {}
