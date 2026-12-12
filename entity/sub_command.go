package entity

import (
	"fmt"
	"strings"
	"sync"

	"github.com/spf13/cobra"
)

var (
	pendingSubCommands   []*pendingSubCommand
	pendingSubCommandsMu sync.Mutex
)

// SubCommandOptions tunes how RegisterSubCommand / RegisterSubCommandFn mount
// a deferred command.
type SubCommandOptions struct {
	// Plain mounts the command(s) as plain CLI commands even under an entity
	// command: they do not inherit the entity's operation annotations, so they
	// are not served over HTTP, documented in OpenAPI, or counted as entity
	// operations. By default a command mounted under an entity becomes one of
	// its actions.
	Plain bool
}

type pendingSubCommand struct {
	parentName string
	plain      bool
	cmd        *cobra.Command
	build      func(parent *cobra.Command)
	// mountedRoots are the roots GenerateCLI already mounted this into.
	mountedRoots map[*cobra.Command]bool
}

// RegisterSubCommand defers attaching cmd as a child of a parent cobra command
// identified by parentName. The attachment is performed by GenerateCLI after
// all entity parents have been created. If no command at parentName exists
// after entity generation, a thin parent command is created to host cmd.
//
// parentName may be a bare command name ("policy") or a slash-delimited path
// ("billing/policy"). A path is resolved one segment at a time beneath root;
// missing intermediates are created as thin grouping commands, and existing
// nodes (including entity-generated parents) are reused.
//
// Use this for non-entity cobra commands that should live under an
// entity-generated parent (or under an arbitrary grouping command).
//
// cmd is a single instance, so it can live under one root only: a process that
// calls GenerateCLI on a second root panics. Use RegisterSubCommandFn there.
//
// Under an entity command cmd becomes one of the entity's actions unless
// SubCommandOptions.Plain is set.
func RegisterSubCommand(parentName string, cmd *cobra.Command, opts ...SubCommandOptions) {
	pendingSubCommandsMu.Lock()
	defer pendingSubCommandsMu.Unlock()
	pendingSubCommands = append(pendingSubCommands, &pendingSubCommand{
		parentName:   parentName,
		plain:        subCommandOptionsOf(opts).Plain,
		cmd:          cmd,
		mountedRoots: map[*cobra.Command]bool{},
	})
}

func subCommandOptionsOf(opts []SubCommandOptions) SubCommandOptions {
	if len(opts) > 1 {
		panic(fmt.Sprintf("clicky: at most one SubCommandOptions may be passed, got %d", len(opts)))
	}
	if len(opts) == 0 {
		return SubCommandOptions{}
	}
	return opts[0]
}

// plainMounts holds the parents a Plain RegisterSubCommandFn builder is
// currently building under; AddNamedCommand does not make their new children
// entity operations.
var plainMounts sync.Map

// isPlainMount reports whether cmd is, or sits beneath, a parent a Plain
// builder is building under.
func isPlainMount(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if _, ok := plainMounts.Load(c); ok {
			return true
		}
	}
	return false
}

func buildPlain(parent *cobra.Command, build func(parent *cobra.Command)) {
	existing := make(map[*cobra.Command]struct{})
	visitSubCommands(parent, func(cmd *cobra.Command) {
		existing[cmd] = struct{}{}
	})

	plainMounts.Store(parent, struct{}{})
	defer plainMounts.Delete(parent)
	build(parent)

	visitSubCommands(parent, func(cmd *cobra.Command) {
		if _, ok := existing[cmd]; !ok {
			MarkLocalOnly(cmd)
		}
	})
}

func visitSubCommands(parent *cobra.Command, visit func(*cobra.Command)) {
	for _, cmd := range parent.Commands() {
		visit(cmd)
		visitSubCommands(cmd, visit)
	}
}

// RegisterSubCommandFn defers running build against a parent cobra command
// identified by parentName. Use this when the subcommand needs to be constructed
// lazily — e.g. AddNamedCommand which both builds and attaches in one call.
//
// parentName accepts the same bare-name-or-slash-path form as RegisterSubCommand.
//
// build runs once for every root GenerateCLI generates, so each root gets its
// own commands; it must build new commands on every call.
//
// Example:
//
//	clicky.RegisterSubCommandFn("correspondence", func(parent *cobra.Command) {
//	    clicky.AddNamedCommand("validate", parent, ValidateOptions{}, runValidate)
//	})
//
// Under an entity command, AddNamedCommand children become entity actions
// (served over HTTP) unless SubCommandOptions.Plain is set, which keeps every
// command the builder adds a plain CLI command:
//
//	clicky.RegisterSubCommandFn("correspondence", func(parent *cobra.Command) {
//	    clicky.AddNamedCommand("export", parent, ExportOptions{}, runExport)
//	}, clicky.SubCommandOptions{Plain: true})
func RegisterSubCommandFn(parentName string, build func(parent *cobra.Command), opts ...SubCommandOptions) {
	pendingSubCommandsMu.Lock()
	defer pendingSubCommandsMu.Unlock()
	pendingSubCommands = append(pendingSubCommands, &pendingSubCommand{
		parentName:   parentName,
		plain:        subCommandOptionsOf(opts).Plain,
		build:        build,
		mountedRoots: map[*cobra.Command]bool{},
	})
}

// flushPendingSubCommands attaches all deferred subcommands to their target
// parents under root. It is called by GenerateCLI, once per root: the
// registrations are kept, so every root a process generates gets them.
//
// A RegisterSubCommandFn builder runs again for each root and gives it its own
// command. A RegisterSubCommand instance is one *cobra.Command, which cobra can
// hang under only one parent; mounting it into a second root panics, because
// silently moving it would strip it from the first.
//
// Generating the same root again mounts only what was registered since.
func flushPendingSubCommands(root *cobra.Command) {
	pendingSubCommandsMu.Lock()
	defer pendingSubCommandsMu.Unlock()

	for _, p := range pendingSubCommands {
		if p.mountedRoots[root] {
			continue
		}
		p.mountedRoots[root] = true
		parent := findOrCreateAtPath(root, p.parentName)
		switch {
		case p.build != nil && p.plain:
			buildPlain(parent, p.build)
		case p.build != nil:
			p.build(parent)
		default:
			if mounted := p.cmd.Parent(); mounted != nil {
				panic(fmt.Sprintf("clicky.RegisterSubCommand: command %q is already mounted under %q and cannot also be mounted under %q; "+
					"register it with RegisterSubCommandFn so each root GenerateCLI builds gets its own instance",
					p.cmd.Name(), mounted.CommandPath(), parent.CommandPath()))
			}
			if p.plain {
				MarkLocalOnly(p.cmd)
			} else if GetCommandOpenAPIMeta(parent) != nil {
				actionName := p.cmd.Name()
				if actionName == "" {
					actionName = p.cmd.Use
				}
				annotateEntityOperationCommand(p.cmd, parent, "action", "", "collection", actionName, "", false, false, false, MCPToolHints{})
			}
			parent.AddCommand(p.cmd)
		}
	}
}

// findOrCreateAtPath resolves a slash-delimited path beneath root, creating
// any missing nodes via findOrCreateChild. A path with no separator behaves
// exactly like findOrCreateChild(root, path). Empty segments (leading/trailing
// or doubled slashes) are skipped.
func findOrCreateAtPath(root *cobra.Command, path string) *cobra.Command {
	cur := root
	for _, segment := range strings.Split(path, "/") {
		if segment == "" {
			continue
		}
		cur = findOrCreateChild(cur, segment)
	}
	return cur
}
