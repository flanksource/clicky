package clicky

import (
	"context"
	"reflect"

	"github.com/flanksource/clicky/formatters"
	"github.com/spf13/pflag"
)

type formatOptionsKey struct{}

// ContextWithFormatOptions returns ctx carrying the format options of the
// request it serves. Format, MustPrint and the WithContext helpers use them in
// place of the process defaults when a call hands them that context, as
// FormatOptions.Context or as the ctx argument.
func ContextWithFormatOptions(ctx context.Context, opts FormatOptions) context.Context {
	return context.WithValue(ctx, formatOptionsKey{}, opts)
}

// FormatOptionsFromContext returns the format options ctx carries, if any.
func FormatOptionsFromContext(ctx context.Context) (FormatOptions, bool) {
	opts, ok := ctx.Value(formatOptionsKey{}).(FormatOptions)
	return opts, ok
}

// ContextWithFormatFlags returns ctx carrying the format flags BindAllFlags
// bound, as they are set now. A CLI run applies those flags to the process in
// the root's pre-run hook (UseFlags); an executor that runs a command's RunE
// for a request passes the command's --format flag here once the request's
// flags are applied, so the request's format reaches the command without
// changing the process. ctx is returned as it is when format is not the flag
// BindAllFlags bound.
func ContextWithFormatFlags(ctx context.Context, format *pflag.Flag) context.Context {
	if format == nil {
		return ctx
	}
	bound := reflect.ValueOf(format.Value)
	if bound.Kind() != reflect.Pointer || bound.Pointer() != reflect.ValueOf(&Flags.Format).Pointer() {
		return ctx
	}
	options := Flags.FormatOptions
	// A captured run is no more a terminal than the process that serves it.
	options.NoColor = options.NoColor || defaultOpts.NoColor
	return ContextWithFormatOptions(ctx, options)
}

// mergeOptions layers opts over the options of the request being served, or
// over the process defaults when there is none. The request is the one caller
// carries, or else the one the last opts.Context carries.
func mergeOptions(caller any, opts ...FormatOptions) FormatOptions {
	ctx := formatters.CallerContext(caller)
	if caller == nil {
		for _, opt := range opts {
			if opt.Context != nil {
				ctx = opt.Context
			}
		}
	}
	base, ok := FormatOptionsFromContext(ctx)
	if !ok {
		base = defaultOpts
	}
	merged := base
	for _, opt := range opts {
		if selectsFormat(opt) {
			merged = clearFormatSelector(merged)
		}
		merged = formatters.MergeOptions(merged, opt)
	}
	return merged
}

func selectsFormat(o FormatOptions) bool {
	return o.Format != "" || len(o.Sinks) > 0 || o.JSON || o.YAML || o.CSV || o.Markdown || o.LLM || o.Pretty || o.HTML || o.PDF || o.Slack
}

func clearFormatSelector(o FormatOptions) FormatOptions {
	o.Format, o.Sinks = "", nil
	o.JSON, o.YAML, o.CSV, o.Markdown, o.LLM, o.Pretty, o.HTML, o.PDF, o.Slack = false, false, false, false, false, false, false, false, false
	return o
}
