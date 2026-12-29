package rpc

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/flanksource/clicky"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/commons/logger"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// globalCaptureMu serializes process-wide os.Stdout/os.Stderr replacement across
// ALL CobraExecutableCommand executions. It replaces CommandExecutor.mutex and
// the MCP server's per-server execution mutex — any code path that swaps the
// global file descriptors (or mutates a shared command's flags before running it)
// must hold this lock.
var globalCaptureMu sync.Mutex

// CobraExecutableCommand adapts a *cobra.Command to entity.ExecutableCommand.
type CobraExecutableCommand struct {
	cmd *cobra.Command
}

// NewCobraExecutableCommand wraps cmd as an entity.ExecutableCommand. It returns
// a nil interface for a nil command so callers can keep their existing
// `if op.Command == nil` guards.
func NewCobraExecutableCommand(cmd *cobra.Command) entity.ExecutableCommand {
	if cmd == nil {
		return nil
	}
	return &CobraExecutableCommand{cmd: cmd}
}

func (c *CobraExecutableCommand) Path() string     { return getCommandPath(c.cmd) }
func (c *CobraExecutableCommand) Name() string     { return c.cmd.Name() }
func (c *CobraExecutableCommand) RootName() string { return rootCommand(c.cmd).Name() }
func (c *CobraExecutableCommand) Runnable() bool   { return c.cmd.Runnable() }
func (c *CobraExecutableCommand) Hidden() bool     { return c.cmd.Hidden }
func (c *CobraExecutableCommand) ServedOnly() bool { return entity.IsServedOnly(c.cmd) }

func (c *CobraExecutableCommand) IsBoolFlag(name string) bool {
	f := c.cmd.Flags().Lookup(name)
	return f != nil && f.Value.Type() == "bool"
}

// Execute applies opts onto the wrapped command and runs a child-less copy with
// the full cobra lifecycle (flag/arg parsing, required-flag validation, RunE),
// capturing everything written to os.Stdout/os.Stderr. The whole call is
// serialized by globalCaptureMu so concurrent callers neither corrupt each
// other's captured streams nor race on the shared command's flag state.
func (c *CobraExecutableCommand) Execute(ctx context.Context, opts entity.ExecuteOptions) (stdout, stderr string, err error) {
	globalCaptureMu.Lock()
	defer globalCaptureMu.Unlock()

	cmd := c.cmd
	restoreInherited := snapshotInheritedFlags(cmd)
	defer func() {
		err = errors.Join(err, restoreInherited())
	}()
	resetCommandState(cmd, opts.WorkingDirFlag)

	// A child-less copy runs RunE directly (no subcommand dispatch, no inherited
	// pre-run hooks). Flags share their parsed values except for the working
	// directory, which has request-local metadata and receives no flag value.
	execCmd := &cobra.Command{
		Use:   cmd.Use,
		Short: cmd.Short,
		Long:  cmd.Long,
		Run:   cmd.Run,
		RunE:  cmd.RunE,
		// The returned error is surfaced via the ExecutionResponse; let cobra not
		// also print usage + "Error: …" into the captured stderr buffer.
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	// The child-less copy skips the root's pre-run hook, which is where a CLI run
	// applies clicky's format flags to the process, so the request's format
	// travels to the command in its context instead.
	if ctx == nil {
		ctx = context.Background()
	}
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		local := *flag
		local.Changed = false
		if local.Name == opts.WorkingDirFlag {
			local.Changed = entity.WorkingDirFromContext(ctx) != ""
			local.Value = contextWorkingDirValue(flag.DefValue)
		}
		execCmd.Flags().AddFlag(&local)
	})
	for name, value := range opts.Flags {
		if flag := execCmd.Flags().Lookup(name); flag != nil {
			if err := setRequestFlag(execCmd.Flags(), flag, value); err != nil {
				return "", "", fmt.Errorf("invalid value for flag %s: %w", name, err)
			}
		}
	}
	for name, value := range opts.FormatOverrides {
		if flag := execCmd.Flags().Lookup(name); flag != nil {
			// Format hints are best effort. A command may reject the server's format.
			_ = setRequestFlag(execCmd.Flags(), flag, value)
		}
	}
	// Captured bindings consult the original command as early as Args.
	// Mirror parsed flags before validation, keeping Visit on the request copy.
	changed := make(map[*pflag.Flag]bool)
	execCmd.Args = func(c *cobra.Command, args []string) error {
		cmd.Flags().VisitAll(func(flag *pflag.Flag) {
			explicit := c.Flags().Changed(flag.Name)
			if flag.Name != opts.WorkingDirFlag && flag.Changed != explicit {
				changed[flag] = flag.Changed
				flag.Changed = explicit
			}
		})
		if cmd.Args != nil {
			return cmd.Args(c, args)
		}
		return cobra.ArbitraryArgs(c, args)
	}
	defer func() {
		for flag, previous := range changed {
			flag.Changed = previous
		}
	}()
	execCmd.SetContext(clicky.ContextWithFormatFlags(ctx, lookupAnyFlag(execCmd, "format")))

	return captureGlobal(execCmd, opts.Args)
}

// FlagSet.Set registers the flag with Visit on the executing command. A
// shared flag may already be marked changed by the host's own parser.
func setRequestFlag(flags *pflag.FlagSet, flag *pflag.Flag, value string) error {
	if flags.Changed(flag.Name) {
		return setFlagValue(flag.Value, value)
	}
	if !isSliceFlag(flag) {
		return flags.Set(flag.Name, value)
	}
	original := flag.Value
	defer func() { flag.Value = original }()
	flag.Value = requestFlagValue{original}
	return flags.Set(flag.Name, value)
}

type requestFlagValue struct{ pflag.Value }

func (v requestFlagValue) Set(value string) error {
	return setFlagValue(v.Value, value)
}

type contextWorkingDirValue string

func (v contextWorkingDirValue) String() string { return string(v) }
func (v contextWorkingDirValue) Type() string   { return "string" }
func (v contextWorkingDirValue) Set(string) error {
	return fmt.Errorf("working directory must be supplied as a request flag")
}

// captureGlobal swaps os.Stdout/os.Stderr to pipes, runs execCmd, and returns the
// captured streams. The caller MUST hold globalCaptureMu.
func captureGlobal(execCmd *cobra.Command, args []string) (stdout, stderr string, err error) {
	var stdoutBuf, stderrBuf bytes.Buffer

	originalStdout := os.Stdout
	originalStderr := os.Stderr
	originalArgs := os.Args
	defer func() {
		os.Stdout = originalStdout
		os.Stderr = originalStderr
		os.Args = originalArgs
	}()

	stdoutReader, stdoutWriter, perr := os.Pipe()
	if perr != nil {
		return "", "", fmt.Errorf("failed to create stdout pipe: %w", perr)
	}
	defer func() {
		if cerr := stdoutReader.Close(); cerr != nil {
			logger.Errorf("failed to close stdout reader: %v", cerr)
		}
	}()

	stderrReader, stderrWriter, perr := os.Pipe()
	if perr != nil {
		_ = stdoutWriter.Close()
		return "", "", fmt.Errorf("failed to create stderr pipe: %w", perr)
	}
	defer func() {
		if cerr := stderrReader.Close(); cerr != nil {
			logger.Errorf("failed to close stderr reader: %v", cerr)
		}
	}()

	os.Stdout = stdoutWriter
	os.Stderr = stderrWriter
	execCmd.SetOut(stdoutWriter)
	execCmd.SetErr(stderrWriter)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, cerr := io.Copy(&stdoutBuf, stdoutReader); cerr != nil {
			logger.Errorf("failed to copy stdout: %v", cerr)
		}
	}()
	go func() {
		defer wg.Done()
		if _, cerr := io.Copy(&stderrBuf, stderrReader); cerr != nil {
			logger.Errorf("failed to copy stderr: %v", cerr)
		}
	}()

	// Cobra falls back to parsing os.Args[1:] when a command's args are nil (see
	// Command.ExecuteC). For a server invocation that would leak the server's own
	// process flags (e.g. --port) into the executed command, so always pass a
	// non-nil slice — an empty request must run the command with no args, not the
	// host process's args.
	if args == nil {
		args = []string{}
	}
	execCmd.SetArgs(args)
	cmdErr := execCmd.Execute()

	_ = stdoutWriter.Close()
	_ = stderrWriter.Close()
	wg.Wait()

	return stdoutBuf.String(), stderrBuf.String(), cmdErr
}

// resetCommandState clears the command's own flag values/args left over from a
// previous invocation so a reused command starts each call from its declared
// defaults. Flags inherited from ancestors are left alone: they are the host
// process's root flags (e.g. `serve --cwd /repo`), not this call's state. The
// working-directory flag is never reset: a call gets it as a request-local copy.
func resetCommandState(cmd *cobra.Command, workingDirFlag string) {
	cmd.SetArgs(nil)
	resetFlagSet(cmd.LocalFlags(), workingDirFlag)
}

// snapshotInheritedFlags records the current value of every flag cmd inherits
// from its ancestors and returns a func that puts them back, so a call that
// sets one of them leaves the process's root flags exactly as it found them.
// The caller MUST hold globalCaptureMu for the whole snapshot/restore window.
func snapshotInheritedFlags(cmd *cobra.Command) func() error {
	type saved struct {
		flag    *pflag.Flag
		value   string
		slice   []string
		changed bool
	}
	var snapshot []saved
	cmd.InheritedFlags().VisitAll(func(flag *pflag.Flag) {
		entry := saved{flag: flag, value: flag.Value.String(), changed: flag.Changed}
		if slice, ok := flag.Value.(pflag.SliceValue); ok {
			entry.slice = slice.GetSlice()
		}
		snapshot = append(snapshot, entry)
	})
	return func() error {
		var errs []error
		for _, entry := range snapshot {
			// Writing back an untouched flag would race unlocked readers of the
			// variable it binds for no gain, so only a flag this call changed is
			// restored.
			if entry.flag.Value.String() == entry.value && entry.flag.Changed == entry.changed {
				continue
			}
			var err error
			if slice, ok := entry.flag.Value.(pflag.SliceValue); ok {
				err = slice.Replace(entry.slice)
			} else {
				err = entry.flag.Value.Set(entry.value)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("restoring inherited flag --%s to %q: %w", entry.flag.Name, entry.value, err))
			}
			entry.flag.Changed = entry.changed
		}
		return errors.Join(errs...)
	}
}

func resetFlagSet(flags *pflag.FlagSet, workingDirFlag string) {
	if flags == nil {
		return
	}
	flags.VisitAll(func(flag *pflag.Flag) {
		if flag.Name == workingDirFlag {
			return
		}
		if isSliceFlag(flag) {
			_ = setFlagValue(flag.Value, strings.TrimSuffix(strings.TrimPrefix(flag.DefValue, "["), "]"))
		} else {
			_ = flag.Value.Set(flag.DefValue)
		}
	})
}

// setFlagValue applies one request value to a flag. A slice flag's value is a
// CSV record — what ExtractRequestFromHTTP builds from a repeated query key and
// csvRecord builds from a JSON array — and replaces the flag's values outright.
// pflag's Set would append to whatever an earlier call (or the reset to the
// "[]" default) left behind.
func setFlagValue(flag pflag.Value, value string) error {
	slice, ok := flag.(pflag.SliceValue)
	if !ok {
		return flag.Set(value)
	}
	items := []string{}
	if value != "" {
		record, err := csv.NewReader(strings.NewReader(value)).Read()
		if err != nil {
			return fmt.Errorf("parsing %q as a CSV record: %w", value, err)
		}
		items = record
	}
	return slice.Replace(items)
}

func lookupAnyFlag(cmd *cobra.Command, name string) *pflag.Flag {
	if flag := cmd.Flags().Lookup(name); flag != nil {
		return flag
	}
	if flag := cmd.PersistentFlags().Lookup(name); flag != nil {
		return flag
	}
	return cmd.InheritedFlags().Lookup(name)
}

// rootCommand walks up to the top-level command.
func rootCommand(cmd *cobra.Command) *cobra.Command {
	for cmd.Parent() != nil {
		cmd = cmd.Parent()
	}
	return cmd
}
