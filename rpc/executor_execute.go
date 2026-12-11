package rpc

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/flanksource/clicky/entity"
	rpchttp "github.com/flanksource/clicky/rpc/http"
)

// ExecuteCommand executes a Cobra command with the given parameters.
func (e *CommandExecutor) ExecuteCommand(op *RPCOperation, req *ExecutionRequest) (any, *ExecutionResponse, error) {
	defer rpchttp.Track(req.ctx(), "command")()
	if !e.config.Enabled {
		resp := &ExecutionResponse{Success: false, Error: "Command execution is disabled", Input: req, CLI: buildCLICommand(op, req)}
		return resp, resp, fmt.Errorf("command execution is disabled")
	}
	if err := e.bindWorkingDir(op, req); err != nil {
		resp := &ExecutionResponse{Success: false, Error: err.Error(), ExitCode: 1, Input: req, CLI: buildCLICommand(op, req)}
		return resp, resp, err
	}
	if op.PagedFunc != nil && req.Flags["format"] == "llm" {
		data, err := executeLLMPaged(req.ctx(), op, req.Flags)
		response := &ExecutionResponse{Success: err == nil, DataIsStructured: true}
		if err != nil {
			response.Error = err.Error()
			response.ExitCode = 1
		}
		return data, response, err
	}

	if op.ContextDataFunc != nil || op.DataFunc != nil {
		var data any
		var err error
		if op.ContextDataFunc != nil {
			data, err = op.ContextDataFunc(req.ctx(), req.Flags, req.Args)
		} else {
			data, err = op.DataFunc(req.Flags, req.Args)
		}
		response := &ExecutionResponse{
			Success: err == nil, ExitCode: 0, CLI: buildCLICommand(op, req), DataIsStructured: err == nil || data != nil,
		}
		if err != nil {
			response.Error, response.ExitCode = err.Error(), 1
			if data != nil {
				return data, response, err
			}
			return response, response, err
		}
		return data, response, nil
	}

	if op.Command == nil {
		resp := &ExecutionResponse{Success: false, Error: "No command associated with operation", Input: req, CLI: buildCLICommand(op, req)}
		return resp, resp, fmt.Errorf("no command found for operation %s", op.Name)
	}

	stdout, stderr, err := op.Command.Execute(req.ctx(), entity.ExecuteOptions{Args: req.Args, Flags: req.Flags})
	parsed, parseErr := parseCommandOutput(stdout)
	response := &ExecutionResponse{
		Success: err == nil, Stdout: stdout, Stderr: stderr, Output: stdout + stderr,
		ExitCode: extractExitCode(err), CLI: buildCLICommand(op, req),
	}
	if err != nil {
		response.Error, response.Message, response.Input = err.Error(), "Command execution failed", req
		return response, response, err
	}
	if parseErr == nil && parsed != nil {
		return parsed, response, nil
	}
	return stdout, response, nil
}

// bindWorkingDir moves the configured working-directory flag from the request's
// flags onto its context. Removing it from the flags is the point: left there,
// the cobra path would write it into the command's inherited flag variable,
// which every concurrent call shares.
func (e *CommandExecutor) bindWorkingDir(op *RPCOperation, req *ExecutionRequest) error {
	name := e.config.WorkingDirFlag
	if name == "" {
		return nil
	}
	dir, ok := req.Flags[name]
	if !ok {
		return nil
	}
	if _, declared := op.Schema.Properties[name]; declared {
		return fmt.Errorf("operation %s declares its own %q flag, which collides with the per-call working directory", op.Name, name)
	}
	if op.DataFunc != nil && op.ContextDataFunc == nil {
		return fmt.Errorf("operation %s takes no context, so it cannot run in a per-call working directory: register it with a context-aware command (AddNamedCommandWithContext)", op.Name)
	}
	ctx, err := entity.ContextWithWorkingDir(req.ctx(), dir, e.config.WorkingDirRoot)
	if err != nil {
		return fmt.Errorf("operation %s: %w", op.Name, err)
	}
	flags := make(map[string]string, len(req.Flags)-1)
	for key, value := range req.Flags {
		if key != name {
			flags[key] = value
		}
	}
	req.Flags, req.Context = flags, ctx
	return nil
}

func parseCommandOutput(stdout string) (any, error) {
	if stdout == "" {
		return nil, fmt.Errorf("no output to parse")
	}
	trimmed := strings.TrimSpace(stdout)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var data any
		if err := json.Unmarshal([]byte(trimmed), &data); err == nil {
			return data, nil
		}
	}
	return nil, fmt.Errorf("unable to parse output")
}
