package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/flanksource/clicky/entity"
)

// EncodedRequest is a parsed CLI invocation in the shape the executor routes
// accept: the inverse of ExtractRequestFromHTTP.
type EncodedRequest struct {
	Method string
	// Path is the operation path with its parameters filled in and escaped,
	// e.g. /api/v1/policy/P%201/recalculate.
	Path  string
	Query url.Values
	// Body is the flat JSON body of a POST or PUT: one key per flag and the
	// positional parameter as an array. Nil for every other method, which the
	// executor reads from the query string only.
	Body map[string]any
	// Files are the local files the file inputs name. When there are any, the
	// request is multipart/form-data: Body's values as form fields and each
	// file as a part the server saves and passes to the command as a path.
	Files []FilePart
}

// FilePart is one local file sent as a part named after its parameter.
type FilePart struct {
	Field string
	Path  string
}

// EncodeRequest turns the flags and args cobra parsed for cmd into the request
// the executor decodes back into the same flags and args. op must be the
// operation the server derived from the same command, i.e. ConvertCommand with
// the server's converter config.
//
// Only flags the user changed are sent, so the server applies its own defaults
// exactly as a local run would. A changed flag the operation does not publish
// (hidden, or a persistent global) is an error rather than silently dropped.
func EncodeRequest(op *RPCOperation, cmd *cobra.Command, args []string) (*EncodedRequest, error) {
	if op == nil {
		return nil, fmt.Errorf("encode request: operation is nil")
	}
	params := map[string]RPCParameter{}
	var positional *RPCParameter
	for i := range op.Parameters {
		param := op.Parameters[i]
		params[param.Name] = param
		if param.Positional {
			positional = &op.Parameters[i]
		}
	}

	flagValues := map[string]string{}
	var unpublished []string
	// LocalNonPersistentFlags is a fresh set that records no changes, so visit
	// the parsed set and keep only the command's own non-persistent flags.
	local := cmd.LocalNonPersistentFlags()
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if local.Lookup(flag.Name) == nil || len(flag.Annotations[cobra.FlagSetByCobraAnnotation]) > 0 {
			return
		}
		if param, ok := params[flag.Name]; !ok || param.Positional {
			unpublished = append(unpublished, "--"+flag.Name)
			return
		}
		flagValues[flag.Name] = entity.FlagRequestValue(flag)
	})
	if len(unpublished) > 0 {
		return nil, fmt.Errorf("%s: %s cannot be sent to the server because the operation does not publish them", op.Name, strings.Join(unpublished, ", "))
	}

	if positional == nil && len(args) > 0 {
		return nil, fmt.Errorf("%s takes no positional arguments, got %q", op.Name, args)
	}
	path, err := fillPath(op, positional, args, flagValues)
	if err != nil {
		return nil, err
	}

	encoded := &EncodedRequest{Method: strings.ToUpper(op.Method), Path: path, Query: url.Values{}}
	bodyMethod := encoded.Method == http.MethodPost || encoded.Method == http.MethodPut
	if encoded.Files, err = fileParts(op, params, positional, flagValues, args); err != nil {
		return nil, err
	}
	if len(encoded.Files) > 0 && !bodyMethod {
		return nil, fmt.Errorf("%s uploads files, which needs a POST or PUT operation, not %s", op.Name, encoded.Method)
	}
	if bodyMethod {
		encoded.Body = map[string]any{}
	}
	for name, value := range flagValues {
		if params[name].In == "path" || params[name].File {
			continue
		}
		if bodyMethod {
			encoded.Body[name] = value
		} else {
			encoded.Query.Set(name, value)
		}
	}
	if positional != nil && positional.In != "path" && !positional.File && len(args) > 0 {
		if bodyMethod {
			encoded.Body[positional.Name] = append([]string(nil), args...)
		} else {
			if err := refuseCommas(op, args); err != nil {
				return nil, err
			}
			encoded.Query[positional.Name] = append([]string(nil), args...)
		}
	}
	return encoded, nil
}

// HTTPRequest builds the request against baseURL (scheme, host and any mount
// path in front of the operation path).
func (e *EncodedRequest) HTTPRequest(ctx context.Context, baseURL string) (*http.Request, error) {
	target := strings.TrimRight(baseURL, "/") + e.Path
	if len(e.Query) > 0 {
		target += "?" + e.Query.Encode()
	}
	var body io.Reader
	contentType := "application/json"
	switch {
	case len(e.Files) > 0:
		form, formType, err := e.multipartBody()
		if err != nil {
			return nil, fmt.Errorf("encode %s %s upload: %w", e.Method, e.Path, err)
		}
		body, contentType = form, formType
	case e.Body != nil:
		data, err := json.Marshal(e.Body)
		if err != nil {
			return nil, fmt.Errorf("encode %s %s body: %w", e.Method, e.Path, err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, e.Method, target, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	return req, nil
}

// fillPath substitutes each {param} of the operation path: the positional
// parameter from args (comma-joined, which the executor splits back apart) and
// any other from its flag value.
func fillPath(op *RPCOperation, positional *RPCParameter, args []string, flagValues map[string]string) (string, error) {
	segments := strings.Split(op.Path, "/")
	for i, segment := range segments {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			continue
		}
		name := strings.TrimSuffix(strings.Trim(segment, "{}"), "...")
		if name == "$" {
			segments[i] = ""
			continue
		}
		var value string
		switch {
		case positional != nil && positional.Name == name:
			if len(args) == 0 {
				return "", fmt.Errorf("%s requires the positional argument %s", op.Name, name)
			}
			if err := refuseCommas(op, args); err != nil {
				return "", err
			}
			value = strings.Join(args, ",")
		default:
			flagValue, ok := flagValues[name]
			if !ok {
				return "", fmt.Errorf("%s requires --%s, which is part of its URL", op.Name, name)
			}
			value = flagValue
		}
		segments[i] = url.PathEscape(value)
	}
	return strings.Join(segments, "/"), nil
}

// refuseCommas rejects an argument the executor would split in two: path and
// query positionals are comma-delimited lists on the wire.
func refuseCommas(op *RPCOperation, args []string) error {
	for _, arg := range args {
		if strings.Contains(arg, ",") {
			return fmt.Errorf("%s: argument %q contains a comma, which the %s request encoding splits into separate arguments", op.Name, arg, op.Method)
		}
	}
	return nil
}
