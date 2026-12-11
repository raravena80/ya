package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestMCPServerInitializeListAndCall(t *testing.T) {
	srv := &Server{
		Version: "0.3.0",
		Defaults: Defaults{
			Machines: []string{"10.0.0.1", "10.0.0.2"},
			User:     "ubuntu",
			Port:     22,
			Timeout:  2,
		},
		LoadInventoryFunc: func() any {
			return map[string]any{"default_user": "ubuntu"}
		},
	}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"ya_inventory","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"ya_ssh","arguments":{"command":"uptime","dry_run":true,"dedupe":true}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"ya_scp","arguments":{"source":"/tmp/a","destination":"/tmp/b","read_only":true}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"unknown_tool","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"unknown_method","params":{}}`,
		`invalid_json`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("Serve returned error: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 9 {
		t.Fatalf("expected 9 responses, got %d:\n%s", len(lines), out.String())
	}

	var r5 map[string]any
	if err := json.Unmarshal([]byte(lines[4]), &r5); err != nil {
		t.Fatalf("unmarshal response 5: %v", err)
	}
	resMap := r5["result"].(map[string]any)
	if resMap["isError"] == true {
		t.Fatalf("expected dry_run ya_ssh to succeed, got: %v", resMap)
	}

	var r6 map[string]any
	if err := json.Unmarshal([]byte(lines[5]), &r6); err != nil {
		t.Fatalf("unmarshal response 6: %v", err)
	}
	resMap6 := r6["result"].(map[string]any)
	if resMap6["isError"] != true {
		t.Fatalf("expected read_only ya_scp to be blocked, got: %v", resMap6)
	}
}
