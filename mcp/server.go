// Copyright © 2017-2026 Ricardo Aravena <raravena80@gmail.com>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/raravena80/ya/common"
	"github.com/raravena80/ya/ops"
)

// Defaults holds default SSH/SCP settings for the MCP server.
type Defaults struct {
	Machines     []string
	User         string
	Port         int
	Key          string
	UseAgent     bool
	AgentSock    string
	Timeout      int
	ReadOnly     bool
	KnownHosts   string
	InsecureHost bool
}

// Server implements a JSON-RPC 2.0 Model Context Protocol (MCP) server over stdio.
type Server struct {
	Version            string
	Defaults           Defaults
	ResolveTargetsFunc func(machines []string, groups []string, fromSSHConfig bool) ([]string, string, int, string, error)
	LoadInventoryFunc  func() any
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type callToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callToolResult struct {
	Content []contentBlock `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

type yaToolArgs struct {
	Machines      []string `json:"machines"`
	Groups        []string `json:"groups"`
	FromSSHConfig bool     `json:"from_ssh_config"`
	HostPatterns  []string `json:"host_patterns"`
	HostExcludes  []string `json:"host_excludes"`
	Command       string   `json:"command"`
	Source        string   `json:"source"`
	Destination   string   `json:"destination"`
	Recursive     bool     `json:"recursive"`
	User          string   `json:"user"`
	Port          int      `json:"port"`
	Key           string   `json:"key"`
	UseAgent      *bool    `json:"use_agent"`
	Timeout       int      `json:"timeout"`
	Dedupe        bool     `json:"dedupe"`
	Diff          bool     `json:"diff"`
	ReadOnly      *bool    `json:"read_only"`
	DryRun        bool     `json:"dry_run"`
	Canary        int      `json:"canary"`
}

// Serve reads newline-delimited JSON-RPC 2.0 MCP requests from r and writes responses to w.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 4*1024*1024)
	enc := json.NewEncoder(w)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var req jsonRPCRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &jsonRPCError{Code: -32700, Message: "Parse error: " + err.Error()},
			})
			continue
		}

		if len(req.ID) == 0 {
			continue
		}

		resp := s.handleRequest(ctx, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) handleRequest(ctx context.Context, req jsonRPCRequest) jsonRPCResponse {
	switch req.Method {
	case "initialize":
		ver := s.Version
		if ver == "" {
			ver = "0.2.0"
		}
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "ya", "version": ver},
			},
		}
	case "ping":
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		}
	case "tools/list":
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": s.toolDefinitions()},
		}
	case "tools/call":
		var params callToolParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "Invalid params: " + err.Error()},
			}
		}
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  s.callTool(ctx, params),
		}
	default:
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32601, Message: fmt.Sprintf("Method not found: %s", req.Method)},
		}
	}
}

func (s *Server) toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "ya_ssh",
			"description": "Execute an SSH command across multiple hosts with glob filtering, output deduplication, canary rollouts, and read-only safety guardrails.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"command"},
				"properties": map[string]any{
					"machines":        map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Target hosts"},
					"groups":          map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Named host groups from ~/.ya.yaml"},
					"from_ssh_config": map[string]any{"type": "boolean", "description": "Auto-discover concrete Host aliases from ~/.ssh/config"},
					"host_patterns":   map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Host glob patterns to include"},
					"host_excludes":   map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Host glob patterns to exclude"},
					"command":         map[string]any{"type": "string", "description": "Shell command to run remotely"},
					"user":            map[string]any{"type": "string"},
					"port":            map[string]any{"type": "integer"},
					"key":             map[string]any{"type": "string"},
					"use_agent":       map[string]any{"type": "boolean"},
					"timeout":         map[string]any{"type": "integer"},
					"dedupe":          map[string]any{"type": "boolean"},
					"diff":            map[string]any{"type": "boolean"},
					"read_only":       map[string]any{"type": "boolean"},
					"dry_run":         map[string]any{"type": "boolean"},
					"canary":          map[string]any{"type": "integer"},
				},
			},
		},
		{
			"name":        "ya_scp",
			"description": "Copy a local file or directory (recursively) to multiple remote hosts over SCP.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"source", "destination"},
				"properties": map[string]any{
					"machines":        map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Target hosts"},
					"groups":          map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Named host groups from ~/.ya.yaml"},
					"from_ssh_config": map[string]any{"type": "boolean", "description": "Auto-discover concrete Host aliases from ~/.ssh/config"},
					"host_patterns":   map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Host glob patterns to include"},
					"host_excludes":   map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Host glob patterns to exclude"},
					"source":          map[string]any{"type": "string", "description": "Local file or directory path"},
					"destination":     map[string]any{"type": "string", "description": "Remote file or directory path"},
					"recursive":       map[string]any{"type": "boolean", "description": "Recursively copy directories"},
					"user":            map[string]any{"type": "string"},
					"port":            map[string]any{"type": "integer"},
					"key":             map[string]any{"type": "string"},
					"use_agent":       map[string]any{"type": "boolean"},
					"timeout":         map[string]any{"type": "integer"},
					"dry_run":         map[string]any{"type": "boolean"},
					"canary":          map[string]any{"type": "integer"},
				},
			},
		},
		{
			"name":        "ya_inventory",
			"description": "Inspect configured default hosts, SSH user, port, and SCP settings from ~/.ya.yaml.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
	}
}

func (s *Server) callTool(ctx context.Context, params callToolParams) callToolResult {
	switch params.Name {
	case "ya_inventory":
		var inv any = map[string]any{}
		if s.LoadInventoryFunc != nil {
			inv = s.LoadInventoryFunc()
		}
		data, _ := json.MarshalIndent(inv, "", "  ")
		return callToolResult{Content: []contentBlock{{Type: "text", Text: string(data)}}}

	case "ya_ssh", "ya_scp":
		var args yaToolArgs
		if len(params.Arguments) > 0 {
			if err := json.Unmarshal(params.Arguments, &args); err != nil {
				return errResult("invalid arguments: " + err.Error())
			}
		}
		op := "ssh"
		if params.Name == "ya_scp" {
			op = "scp"
		}
		return s.runOp(ctx, op, args)

	default:
		return errResult(fmt.Sprintf("unknown tool %q", params.Name))
	}
}

func (s *Server) runOp(ctx context.Context, op string, args yaToolArgs) callToolResult {
	machines := args.Machines
	u := s.Defaults.User
	p := s.Defaults.Port
	k := s.Defaults.Key

	if s.ResolveTargetsFunc != nil {
		resolved, gUser, gPort, gKey, err := s.ResolveTargetsFunc(args.Machines, args.Groups, args.FromSSHConfig)
		if err != nil {
			return errResult(err.Error())
		}
		machines = resolved
		if gUser != "" {
			u = gUser
		}
		if gPort > 0 {
			p = gPort
		}
		if gKey != "" {
			k = gKey
		}
	} else if len(machines) == 0 {
		machines = s.Defaults.Machines
	}
	if args.User != "" {
		u = args.User
	}
	if args.Port > 0 {
		p = args.Port
	}
	if p <= 0 {
		p = 22
	}
	if args.Key != "" {
		k = args.Key
	}
	useAg := s.Defaults.UseAgent
	if args.UseAgent != nil {
		useAg = *args.UseAgent
	}
	tSec := s.Defaults.Timeout
	if args.Timeout > 0 {
		tSec = args.Timeout
	}
	if tSec <= 0 {
		tSec = 5
	}
	ro := s.Defaults.ReadOnly
	if args.ReadOnly != nil {
		ro = *args.ReadOnly
	}

	report := ops.ExecuteReport(ctx,
		common.SetOp(op),
		common.SetMachines(machines),
		common.SetHostPatterns(args.HostPatterns),
		common.SetHostExcludes(args.HostExcludes),
		common.SetCmd(args.Command),
		common.SetSource(args.Source),
		common.SetDestination(args.Destination),
		common.SetIsRecursive(args.Recursive),
		common.SetUser(u),
		common.SetPort(p),
		common.SetKey(k),
		common.SetUseAgent(useAg),
		common.SetAgentSock(s.Defaults.AgentSock),
		common.SetTimeout(tSec),
		common.SetReadOnly(ro),
		common.SetDryRun(args.DryRun),
		common.SetDedupe(args.Dedupe),
		common.SetDiff(args.Diff),
		common.SetCanary(args.Canary),
		common.SetKnownHosts(s.Defaults.KnownHosts),
		common.SetInsecureHost(s.Defaults.InsecureHost),
	)

	data, _ := json.MarshalIndent(report, "", "  ")
	return callToolResult{
		Content: []contentBlock{{Type: "text", Text: string(data)}},
		IsError: !report.OK,
	}
}

func errResult(msg string) callToolResult {
	rep := ops.RunReport{OK: false, Error: msg}
	data, _ := json.MarshalIndent(rep, "", "  ")
	return callToolResult{
		Content: []contentBlock{{Type: "text", Text: string(data)}},
		IsError: true,
	}
}
