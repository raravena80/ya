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

package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/raravena80/ya/mcp"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// InputPayload defines the structured JSON input accepted via --input-json.
type InputPayload struct {
	Machines      []string `json:"machines,omitempty"`
	Groups        []string `json:"groups,omitempty"`
	HostsCmd      string   `json:"hosts_cmd,omitempty"`
	HostsFile     string   `json:"hosts_file,omitempty"`
	FromSSHConfig *bool    `json:"from_ssh_config,omitempty"`
	HostPatterns  []string `json:"host_patterns,omitempty"`
	HostExcludes  []string `json:"host_excludes,omitempty"`
	Command       string   `json:"command,omitempty"`
	Source        string   `json:"source,omitempty"`
	Destination   string   `json:"destination,omitempty"`
	Recursive     *bool    `json:"recursive,omitempty"`
	User          string   `json:"user,omitempty"`
	Port          int      `json:"port,omitempty"`
	Key           string   `json:"key,omitempty"`
	UseAgent      *bool    `json:"use_agent,omitempty"`
	Timeout       int      `json:"timeout,omitempty"`
	Dedupe        *bool    `json:"dedupe,omitempty"`
	ReadOnly      *bool    `json:"read_only,omitempty"`
	DryRun        *bool    `json:"dry_run,omitempty"`
	Canary        int      `json:"canary,omitempty"`
}

// InventoryInfo summarizes configured defaults in ~/.ya.yaml for agent self-discovery.
type InventoryInfo struct {
	ConfigFile       string      `json:"config_file,omitempty"`
	DefaultUser      string      `json:"default_user"`
	DefaultPort      int         `json:"default_port"`
	DefaultKey       string      `json:"default_key,omitempty"`
	UseAgent         bool        `json:"use_agent"`
	DefaultMachines  []string    `json:"default_machines,omitempty"`
	DefaultHostsCmd  string      `json:"default_hosts_cmd,omitempty"`
	DefaultHostsFile string      `json:"default_hosts_file,omitempty"`
	FromSSHConfig    bool        `json:"from_ssh_config,omitempty"`
	SSHConfigHosts   []string    `json:"ssh_config_hosts,omitempty"`
	Groups           []GroupInfo `json:"groups,omitempty"`
	DefaultCommand   string      `json:"default_ssh_command,omitempty"`
	DefaultSource    string      `json:"default_scp_source,omitempty"`
	DefaultDest      string      `json:"default_scp_destination,omitempty"`
}

// LoadInventory returns the current configured inventory.
func LoadInventory() InventoryInfo {
	p := viper.GetInt("ya.port")
	if p <= 0 {
		p = 22
	}
	sshHosts, _ := DiscoverSSHConfigHosts(viper.GetString("ya.ssh_config"), "")
	return InventoryInfo{
		ConfigFile:       viper.ConfigFileUsed(),
		DefaultUser:      viper.GetString("ya.user"),
		DefaultPort:      p,
		DefaultKey:       viper.GetString("ya.key"),
		UseAgent:         viper.GetBool("ya.useagent"),
		DefaultMachines:  viper.GetStringSlice("ya.machines"),
		DefaultHostsCmd:  viper.GetString("ya.hosts_cmd"),
		DefaultHostsFile: viper.GetString("ya.hosts_file"),
		FromSSHConfig:    viper.GetBool("ya.from_ssh_config"),
		SSHConfigHosts:   sshHosts,
		Groups:           loadConfiguredGroups(),
		DefaultCommand:   viper.GetString("ya.ssh.command"),
		DefaultSource:    viper.GetString("ya.scp.src"),
		DefaultDest:      viper.GetString("ya.scp.dst"),
	}
}

var schemaCmd = &cobra.Command{
	Use:   "schema",
	Short: "Print machine-readable JSON schema and capabilities for AI agents",
	RunE: func(cmd *cobra.Command, args []string) error {
		doc := map[string]any{
			"name":        "ya",
			"version":     Version,
			"description": "Agent-friendly parallel SSH command runner and recursive SCP file copier with structured JSON output, output deduplication, safety guardrails, and built-in MCP server.",
			"subcommands": []map[string]string{
				{"name": "ssh", "description": "Run a shell command across multiple servers over SSH"},
				{"name": "scp", "description": "Copy files or directories (recursively) across multiple servers over SCP"},
				{"name": "inventory", "description": "Output configured default machines and settings as JSON"},
				{"name": "schema", "description": "Output machine-readable JSON schema for CLI flags, input/output contracts, and MCP tools"},
				{"name": "mcp", "description": "Start a JSON-RPC 2.0 Model Context Protocol (MCP) server over stdio"},
			},
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(doc)
	},
}

var inventoryCmd = &cobra.Command{
	Use:   "inventory",
	Short: "Output configured default machines and settings as JSON",
	RunE: func(cmd *cobra.Command, args []string) error {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(LoadInventory())
	},
}

var (
	mcpReadOnly bool
	mcpInstall  bool
)

func installMCPConfig(binaryName string, readOnly bool) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		exePath = binaryName
	}
	mcpArgs := []string{"mcp"}
	if readOnly {
		mcpArgs = append(mcpArgs, "--read-only")
	}

	targets := []string{
		filepath.Join(home, ".claude.json"),
		filepath.Join(home, ".cursor", "mcp.json"),
		filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"),
	}

	var updated []string
	for _, cfgPath := range targets {
		if err := os.MkdirAll(filepath.Dir(cfgPath), 0755); err != nil {
			continue
		}
		root := make(map[string]any)
		if data, err := os.ReadFile(cfgPath); err == nil && len(data) > 0 {
			_ = json.Unmarshal(data, &root)
		}
		servers, ok := root["mcpServers"].(map[string]any)
		if !ok || servers == nil {
			servers = make(map[string]any)
		}
		servers[binaryName] = map[string]any{
			"command": exePath,
			"args":    mcpArgs,
		}
		root["mcpServers"] = servers
		out, err := json.MarshalIndent(root, "", "  ")
		if err != nil {
			continue
		}
		if err := os.WriteFile(cfgPath, append(out, '\n'), 0644); err == nil {
			updated = append(updated, cfgPath)
		}
	}
	return updated, nil
}

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Start the built-in Model Context Protocol (MCP) server over stdio (or register via --install)",
	RunE: func(cmd *cobra.Command, args []string) error {
		ro := viper.GetBool("ya.read-only")
		if cmd.Flags().Changed("read-only") {
			ro = mcpReadOnly
		}
		if mcpInstall {
			updated, err := installMCPConfig("ya", ro)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(os.Stdout, "✓ Registered ya MCP server in: %v\n", updated)
			return nil
		}
		srv := &mcp.Server{
			Version: Version,
			Defaults: mcp.Defaults{
				Machines:     viper.GetStringSlice("ya.machines"),
				User:         viper.GetString("ya.user"),
				Port:         viper.GetInt("ya.port"),
				Key:          viper.GetString("ya.key"),
				UseAgent:     viper.GetBool("ya.useagent"),
				AgentSock:    viper.GetString("ya.agentsock"),
				Timeout:      viper.GetInt("ya.timeout"),
				ReadOnly:     ro,
				InsecureHost: true,
			},
			ResolveTargetsFunc: func(machines []string, groups []string, fromSSHCfg bool) ([]string, string, int, string, error) {
				opts := DiscoveryOptions{
					Machines:      machines,
					Groups:        groups,
					FromSSHConfig: fromSSHCfg,
					SSHConfigFile: viper.GetString("ya.ssh_config"),
				}
				if len(machines) == 0 && len(groups) == 0 && !fromSSHCfg {
					opts.Machines = viper.GetStringSlice("ya.machines")
					opts.HostsCmd = viper.GetString("ya.hosts_cmd")
					opts.HostsFile = viper.GetString("ya.hosts_file")
					opts.FromSSHConfig = viper.GetBool("ya.from_ssh_config")
				}
				return ResolveDynamicTargets(opts)
			},
			LoadInventoryFunc: func() any {
				return LoadInventory()
			},
		}
		return srv.Serve(context.Background(), os.Stdin, os.Stdout)
	},
}

func init() {
	mcpCmd.Flags().BoolVar(&mcpReadOnly, "read-only", false, "Enforce read-only policy for all MCP calls")
	mcpCmd.Flags().BoolVar(&mcpInstall, "install", false, "Auto-register ya MCP server in Claude Code, Cursor, and Antigravity")
	RootCmd.AddCommand(schemaCmd)
	RootCmd.AddCommand(inventoryCmd)
	RootCmd.AddCommand(mcpCmd)
}
