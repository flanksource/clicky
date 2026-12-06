package rpc

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/flanksource/clicky/entity"
)

// DefaultMaxUploadBytes caps one uploaded file when ExecutorConfig sets no
// MaxUploadBytes.
const DefaultMaxUploadBytes int64 = 32 << 20

// maxFormFieldBytes caps one non-file form field of a multipart request.
const maxFormFieldBytes = 1 << 20

// fileParts lists the local files the operation's file inputs name, checking
// each is a regular file: directories are refused rather than walked.
func fileParts(op *RPCOperation, params map[string]RPCParameter, positional *RPCParameter, flagValues map[string]string, args []string) ([]FilePart, error) {
	var parts []FilePart
	names := make([]string, 0, len(flagValues))
	for name := range flagValues {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if params[name].File {
			parts = append(parts, FilePart{Field: name, Path: flagValues[name]})
		}
	}
	if positional != nil && positional.File {
		if positional.In == "path" {
			return nil, fmt.Errorf("%s: positional %s is a file input but is part of the URL, which cannot carry a file", op.Name, positional.Name)
		}
		for _, arg := range args {
			parts = append(parts, FilePart{Field: positional.Name, Path: arg})
		}
	}
	for _, part := range parts {
		info, err := os.Stat(part.Path)
		if err != nil {
			return nil, fmt.Errorf("%s: file input %s: %w", op.Name, part.Field, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%s: file input %s: %s is a directory; only single files are uploaded", op.Name, part.Field, part.Path)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: file input %s: %s is not a regular file", op.Name, part.Field, part.Path)
		}
	}
	return parts, nil
}

// multipartBody writes Body's values as form fields, in name order, then each
// file as a part named after its parameter.
func (e *EncodedRequest) multipartBody() (io.Reader, string, error) {
	var buffer bytes.Buffer
	form := multipart.NewWriter(&buffer)
	names := make([]string, 0, len(e.Body))
	for name := range e.Body {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		values, ok := e.Body[name].([]string)
		if !ok {
			values = []string{fmt.Sprint(e.Body[name])}
		}
		for _, value := range values {
			if err := form.WriteField(name, value); err != nil {
				return nil, "", err
			}
		}
	}
	for _, part := range e.Files {
		if err := writeFilePart(form, part); err != nil {
			return nil, "", err
		}
	}
	if err := form.Close(); err != nil {
		return nil, "", err
	}
	return &buffer, form.FormDataContentType(), nil
}

func writeFilePart(form *multipart.Writer, part FilePart) error {
	file, err := os.Open(part.Path)
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck
	writer, err := form.CreateFormFile(part.Field, filepath.Base(part.Path))
	if err != nil {
		return err
	}
	_, err = io.Copy(writer, file)
	return err
}

func isMultipartRequest(r *http.Request) bool {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mediaType == "multipart/form-data"
}

// readMultipart decodes a multipart request for an operation with file inputs:
// form fields like JSON body fields, and each file part saved into the
// request's upload directory with its path standing in for the client's.
func (e *CommandExecutor) readMultipart(r *http.Request, op *RPCOperation, req *ExecutionRequest) error {
	if !hasFileInputs(op) {
		return entity.NewStatusErrorf(http.StatusUnsupportedMediaType, "unsupported_media_type",
			"%s takes no file inputs; send its arguments as JSON", op.Name)
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return entity.NewStatusErrorf(http.StatusBadRequest, "invalid_parameters", "read multipart request: %v", err)
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return entity.NewStatusErrorf(http.StatusBadRequest, "invalid_parameters", "read multipart request: %v", err)
		}
		err = e.readPart(op, req, part)
		_ = part.Close()
		if err != nil {
			return err
		}
	}
}

func (e *CommandExecutor) readPart(op *RPCOperation, req *ExecutionRequest, part *multipart.Part) error {
	name := part.FormName()
	param, declared := operationParameter(op, name)
	if part.FileName() == "" {
		value, err := io.ReadAll(io.LimitReader(part, maxFormFieldBytes+1))
		if err != nil {
			return entity.NewStatusErrorf(http.StatusBadRequest, "invalid_parameters", "read form field %s: %v", name, err)
		}
		if len(value) > maxFormFieldBytes {
			return entity.NewStatusErrorf(http.StatusRequestEntityTooLarge, "field_too_large", "form field %s exceeds %d bytes", name, maxFormFieldBytes)
		}
		return setFormValue(op, req, name, string(value))
	}
	if !declared || !param.File {
		return entity.NewStatusErrorf(http.StatusBadRequest, "invalid_parameters", "%s is not a file input of %s", name, op.Name)
	}
	path, err := req.saveUpload(part, e.config.maxUploadBytes())
	if err != nil {
		return err
	}
	return setFormValue(op, req, name, path)
}

// setFormValue applies one form value: the positional's values accumulate as
// args, a flag may be given once.
func setFormValue(op *RPCOperation, req *ExecutionRequest, name, value string) error {
	if IsPositionalArgument(op, name) {
		req.Args = append(req.Args, value)
		return nil
	}
	if _, seen := req.Flags[name]; seen {
		return entity.NewStatusErrorf(http.StatusBadRequest, "invalid_parameters", "form field %s is given more than once", name)
	}
	text, err := FlagValue(op, name, value)
	if err != nil {
		return fmt.Errorf("flag %s: %w", name, err)
	}
	req.Flags[name] = text
	return nil
}

func operationParameter(op *RPCOperation, name string) (RPCParameter, bool) {
	for _, param := range op.Parameters {
		if param.Name == name {
			return param, true
		}
	}
	return RPCParameter{}, false
}

func hasFileInputs(op *RPCOperation) bool {
	for _, param := range op.Parameters {
		if param.File {
			return true
		}
	}
	return false
}

func (c *ExecutorConfig) maxUploadBytes() int64 {
	if c.MaxUploadBytes > 0 {
		return c.MaxUploadBytes
	}
	return DefaultMaxUploadBytes
}

// saveUpload writes one file part under the request's upload directory, in a
// numbered subdirectory so two uploads with the same name both keep it, and
// returns its path.
func (req *ExecutionRequest) saveUpload(part *multipart.Part, limit int64) (string, error) {
	name := filepath.Base(part.FileName())
	if name == "." || name == ".." || name == string(filepath.Separator) || strings.ContainsAny(name, `/\`) {
		return "", entity.NewStatusErrorf(http.StatusBadRequest, "invalid_parameters", "file part %s has an unusable file name %q", part.FormName(), part.FileName())
	}
	if req.uploadDir == "" {
		dir, err := os.MkdirTemp("", "clicky-upload-*")
		if err != nil {
			return "", fmt.Errorf("create upload directory: %w", err)
		}
		req.uploadDir = dir
	}
	req.uploads++
	dir := filepath.Join(req.uploadDir, strconv.Itoa(req.uploads))
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", fmt.Errorf("create upload directory: %w", err)
	}
	path := filepath.Join(dir, name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("save upload %s: %w", part.FormName(), err)
	}
	written, err := io.Copy(file, io.LimitReader(part, limit+1))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", fmt.Errorf("save upload %s: %w", part.FormName(), err)
	}
	if written > limit {
		return "", entity.NewStatusErrorf(http.StatusRequestEntityTooLarge, "upload_too_large",
			"file %s (%s) exceeds the %d-byte upload limit", part.FormName(), name, limit)
	}
	return path, nil
}

// Cleanup removes the files uploaded with the request. It is safe to call on a
// nil request and more than once.
func (req *ExecutionRequest) Cleanup() error {
	if req == nil || req.uploadDir == "" {
		return nil
	}
	dir := req.uploadDir
	req.uploadDir = ""
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove uploads: %w", err)
	}
	return nil
}
