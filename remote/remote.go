// Package remote runs a clicky CLI's commands against a server that serves the
// same command tree over the rpc executor routes, instead of in this process.
//
// A host installs it once, after the command tree is complete. A Resolve
// function decides per invocation whether a remote Target is active (a logged-in
// context); when it is, each command's parsed flags and args are encoded with
// rpc.EncodeRequest, sent, and the typed result is decoded into the command's
// declared response type and rendered locally through entity.RenderResult — so
// --format table/json/tree output is the same as a local run.
package remote

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/flanksource/clicky/entity"
)

const annotationClientCommand = "clicky.remote/client"

// DefaultPathPrefix is the executor mount the rpc server defaults to.
const DefaultPathPrefix = "/api/v1"

// Target is a server that runs commands for this CLI.
type Target struct {
	// Name identifies the target in messages, e.g. the context name.
	Name string
	// BaseURL is the server's origin plus any mount path, without the executor
	// prefix: https://oipa.example.com.
	BaseURL string
	// PathPrefix is the executor prefix the server mounts commands under; it
	// must match the server's ExecutorConfig.PathPrefix. Empty means /api/v1.
	PathPrefix string
	// Headers are sent on every request, e.g. a server-side context selector.
	Headers map[string]string
	// Token returns the bearer token for a request; nil sends none. It is
	// called per request so a refreshing source can rotate tokens.
	Token func(ctx context.Context) (string, error)
	// LoginHint is the command that re-authenticates, quoted in a 401 error.
	LoginHint string
	// HTTPClient sends the requests; nil means http.DefaultClient.
	HTTPClient *http.Client
	// TaskPathPrefix is where the server mounts the task API
	// (task.RegisterHandlers), followed when a command starts a background run.
	// Empty means the executor's PathPrefix.
	TaskPathPrefix string
}

func (t *Target) pathPrefix() string {
	if t.PathPrefix == "" {
		return DefaultPathPrefix
	}
	return t.PathPrefix
}

func (t *Target) taskPathPrefix() string {
	if t.TaskPathPrefix == "" {
		return strings.TrimRight(t.pathPrefix(), "/")
	}
	return strings.TrimRight(t.TaskPathPrefix, "/")
}

// authorize adds the target's headers and bearer token to req.
func (t *Target) authorize(ctx context.Context, req *http.Request) error {
	for key, value := range t.Headers {
		req.Header.Set(key, value)
	}
	if t.Token == nil {
		return nil
	}
	token, err := t.Token(ctx)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return nil
}

func (t *Target) httpClient() *http.Client {
	if t.HTTPClient == nil {
		return http.DefaultClient
	}
	return t.HTTPClient
}

// Options configures Install.
type Options struct {
	// Resolve returns the target cmd should run against, or nil to run it
	// locally. It is called after flag parsing and the persistent pre-runs, so
	// it may read --context style flags.
	Resolve func(cmd *cobra.Command) (*Target, error)
	// NoWait reports whether cmd should return the id of a background run the
	// server started instead of following it to completion, e.g. from a host
	// --no-wait flag. Nil always follows.
	NoWait func(cmd *cobra.Command) bool
}

// MarkClientCommand makes a command (and its subtree) always run in this
// process, even with a remote target active: login, logout, context
// management, version, completion.
func MarkClientCommand(cmd *cobra.Command) {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annotationClientCommand] = "true"
}

// IsClientCommand reports whether cmd or a parent is marked as a client command.
func IsClientCommand(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Annotations[annotationClientCommand] == "true" {
			return true
		}
	}
	return false
}

// Install wraps every runnable command under root so that, while Resolve
// returns a target, it runs on that server. Call it once the command tree is
// complete, after any other whole-tree pass that replaces RunE (for example
// entity.RefuseServedOnlyCommands, so served-only commands run remotely).
func Install(root *cobra.Command, opts Options) {
	if opts.Resolve == nil {
		panic("remote.Install: Options.Resolve is required")
	}
	visit(root, func(cmd *cobra.Command) {
		if cmd.Runnable() {
			wrap(cmd, opts)
		}
	})
}

func visit(cmd *cobra.Command, fn func(*cobra.Command)) {
	fn(cmd)
	for _, child := range cmd.Commands() {
		visit(child, fn)
	}
}

func wrap(cmd *cobra.Command, opts Options) {
	runE, run := cmd.RunE, cmd.Run
	cmd.Run = nil
	cmd.RunE = func(c *cobra.Command, args []string) error {
		local := func() error {
			if runE != nil {
				return runE(c, args)
			}
			run(c, args)
			return nil
		}
		if IsClientCommand(c) {
			return local()
		}
		target, err := opts.Resolve(c)
		if err != nil {
			return err
		}
		if target == nil {
			return local()
		}
		// A Plain sub command has no route either, so a remote context cannot run it.
		if entity.IsLocalOnly(c) || entity.IsPlain(c) {
			return fmt.Errorf("%s runs only in this process and cannot run against the remote context %q; select a local context to use it", c.CommandPath(), target.Name)
		}
		return Run(c.Context(), target, c, args, CallOptions{NoWait: opts.NoWait != nil && opts.NoWait(c)})
	}
}
