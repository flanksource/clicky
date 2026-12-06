package flags

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	fileInputAnnotation = "clicky/file-input"
	fileArgsAnnotation  = "clicky/file-args"
	// FileInputExtension marks a file input in the operation schema.
	FileInputExtension = "x-clicky-file"
)

// MarkFileInput declares that flag names one local file. A remote client
// uploads the file's contents instead of sending its path, and the server hands
// the command the path of its own copy. Only a string flag can name one file.
func MarkFileInput(flag *pflag.Flag) error {
	if flag.Value.Type() != "string" {
		return fmt.Errorf("--%s: a file input must be a string flag, not %s", flag.Name, flag.Value.Type())
	}
	if flag.Annotations == nil {
		flag.Annotations = map[string][]string{}
	}
	flag.Annotations[fileInputAnnotation] = []string{"true"}
	return nil
}

// IsFileInput reports whether MarkFileInput (or a `file:"true"` tag) marked flag.
func IsFileInput(flag *pflag.Flag) bool {
	return len(flag.Annotations[fileInputAnnotation]) > 0
}

// MarkFileArgs declares that every positional argument of cmd names one local
// file, uploaded the same way as a MarkFileInput flag.
func MarkFileArgs(cmd *cobra.Command) {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[fileArgsAnnotation] = "true"
}

// HasFileArgs reports whether MarkFileArgs (or a `file:"true"` args field)
// marked cmd's positional arguments as files.
func HasFileArgs(cmd *cobra.Command) bool {
	return cmd.Annotations[fileArgsAnnotation] == "true"
}
