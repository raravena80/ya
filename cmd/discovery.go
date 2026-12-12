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
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// GroupInfo describes a named host group in ~/.ya.yaml.
type GroupInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	User        string   `json:"user,omitempty"`
	Port        int      `json:"port,omitempty"`
	Key         string   `json:"key,omitempty"`
	HostsCmd    string   `json:"hosts_cmd,omitempty"`
	HostsFile   string   `json:"hosts_file,omitempty"`
	SSHConfig   string   `json:"ssh_config,omitempty"`
	Machines    []string `json:"machines"`
}

// DiscoveryOptions specifies all static and dynamic host target sources for ya.
type DiscoveryOptions struct {
	Machines      []string
	Groups        []string
	HostsCmd      string
	HostsFile     string
	FromSSHConfig bool
	SSHConfigFile string
	Stdin         io.Reader
}

// ParseHostOutput parses hostnames/IPs from dynamic command or file output.
// Supports JSON arrays of strings (["host1", "host2"]), JSON arrays of objects
// ([{"host": "host1"}, {"hostname": "host2"}, {"ip": "1.2.3.4"}]), or newline/comma/space-separated text
// with '#' comments ignored.
func ParseHostOutput(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}

	var hosts []string
	seen := make(map[string]bool)
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h != "" && !seen[h] {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}

	if strings.HasPrefix(trimmed, "[") {
		var strSlice []string
		if err := json.Unmarshal([]byte(trimmed), &strSlice); err == nil {
			for _, h := range strSlice {
				add(h)
			}
			return hosts
		}
		var objSlice []map[string]any
		if err := json.Unmarshal([]byte(trimmed), &objSlice); err == nil {
			for _, obj := range objSlice {
				for _, k := range []string{"host", "hostname", "ip", "address", "name", "dns_name"} {
					if v, ok := obj[k].(string); ok && v != "" {
						add(v)
						break
					}
				}
			}
			return hosts
		}
	}

	for _, line := range strings.Split(trimmed, "\n") {
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = line[:idx]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, field := range strings.FieldsFunc(line, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == '\r'
		}) {
			add(field)
		}
	}
	return hosts
}

// RunHostsCmd executes a shell command to dynamically discover hosts.
// It fails if the command exits non-zero, times out, fails in a pipeline, or returns zero hosts.
func RunHostsCmd(cmdStr string) ([]string, error) {
	cmdStr = strings.TrimSpace(cmdStr)
	if cmdStr == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var c *exec.Cmd
	if bashPath, err := exec.LookPath("bash"); err == nil {
		c = exec.CommandContext(ctx, bashPath, "-o", "pipefail", "-c", cmdStr)
	} else {
		c = exec.CommandContext(ctx, "sh", "-c", cmdStr)
	}

	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr

	if err := c.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("dynamic discovery command %q timed out after 15s", cmdStr)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail != "" {
			return nil, fmt.Errorf("dynamic discovery command %q failed: %w (%s)", cmdStr, err, detail)
		}
		return nil, fmt.Errorf("dynamic discovery command %q failed: %w", cmdStr, err)
	}

	hosts := ParseHostOutput(stdout.String())
	if len(hosts) == 0 {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return nil, fmt.Errorf("dynamic discovery command %q returned no hosts (stderr: %s)", cmdStr, detail)
		}
		return nil, fmt.Errorf("dynamic discovery command %q returned no hosts", cmdStr)
	}
	return hosts, nil
}

// ReadHostsFile reads hosts from a file path or stdin ("-").
func ReadHostsFile(path string, stdin io.Reader) ([]string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil
	}
	var data []byte
	var err error
	if path == "-" {
		if stdin == nil {
			stdin = os.Stdin
		}
		data, err = io.ReadAll(stdin)
	} else {
		path = expandHomeDir(path)
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, fmt.Errorf("reading hosts_file %q: %w", path, err)
	}
	hosts := ParseHostOutput(string(data))
	if len(hosts) == 0 {
		return nil, fmt.Errorf("hosts_file %q contained no hosts", path)
	}
	return hosts, nil
}

// DiscoverSSHConfigHosts returns concrete (non-wildcard) Host aliases defined in
// the given OpenSSH config file (or ~/.ssh/config if empty), following Include directives.
func DiscoverSSHConfigHosts(configPath string, pattern string) ([]string, error) {
	if configPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		configPath = filepath.Join(home, ".ssh", "config")
	}
	if _, err := os.Stat(configPath); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	rawHosts := parseSSHConfigHostsFile(configPath, make(map[string]bool))
	seen := make(map[string]bool)
	var hosts []string
	for _, h := range rawHosts {
		if strings.ContainsAny(h, "*?!") {
			continue
		}
		if pattern != "" && pattern != "*" {
			if ok, err := filepath.Match(pattern, h); err != nil || !ok {
				continue
			}
		}
		if !seen[h] {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	return hosts, nil
}

func parseSSHConfigHostsFile(configPath string, visited map[string]bool) []string {
	absPath, err := filepath.Abs(expandHomeDir(configPath))
	if err != nil {
		absPath = configPath
	}
	if visited[absPath] {
		return nil
	}
	visited[absPath] = true

	f, err := os.Open(absPath)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	var hosts []string
	baseDir := filepath.Dir(absPath)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		key, val := splitDirective(line)
		switch strings.ToLower(key) {
		case "include":
			for _, incPat := range strings.Fields(val) {
				incPat = expandHomeDir(strings.Trim(incPat, "\""))
				if !filepath.IsAbs(incPat) && baseDir != "" {
					incPat = filepath.Join(baseDir, incPat)
				}
				if matches, gerr := filepath.Glob(incPat); gerr == nil {
					for _, m := range matches {
						hosts = append(hosts, parseSSHConfigHostsFile(m, visited)...)
					}
				}
			}
		case "host":
			hosts = append(hosts, strings.Fields(val)...)
		}
	}
	return hosts
}

func splitDirective(line string) (string, string) {
	for i, r := range line {
		if r == ' ' || r == '\t' || r == '=' {
			return strings.TrimSpace(line[:i]), strings.TrimSpace(strings.TrimLeft(line[i:], " \t="))
		}
	}
	return "", ""
}

func expandHomeDir(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func loadConfiguredGroups() []GroupInfo {
	rawGroups := viper.GetStringMap("ya.groups")
	if len(rawGroups) == 0 {
		return nil
	}
	names := make([]string, 0, len(rawGroups))
	for k := range rawGroups {
		names = append(names, k)
	}
	sort.Strings(names)

	var groups []GroupInfo
	for _, name := range names {
		prefix := "ya.groups." + name
		var g GroupInfo
		g.Name = name
		machines := viper.GetStringSlice(prefix + ".machines")
		if len(machines) == 0 {
			machines = viper.GetStringSlice(prefix + ".hosts")
		}
		g.Description = viper.GetString(prefix + ".description")
		g.User = viper.GetString(prefix + ".user")
		g.Port = viper.GetInt(prefix + ".port")
		g.Key = viper.GetString(prefix + ".key")
		g.HostsCmd = viper.GetString(prefix + ".hosts_cmd")
		g.HostsFile = viper.GetString(prefix + ".hosts_file")
		g.SSHConfig = viper.GetString(prefix + ".ssh_config")

		if len(machines) > 0 || g.HostsCmd != "" || g.HostsFile != "" || g.SSHConfig != "" || g.Description != "" || g.User != "" {
			g.Machines = machines
		} else if directSlice := viper.GetStringSlice(prefix); len(directSlice) > 0 {
			g.Machines = directSlice
		}
		groups = append(groups, g)
	}
	return groups
}

// ResolveDynamicTargets merges explicit machines, named groups, --hosts-cmd, --hosts-file, and --from-ssh-config.
func ResolveDynamicTargets(opts DiscoveryOptions) (machines []string, groupUser string, groupPort int, groupKey string, err error) {
	seen := make(map[string]bool)
	addMachine := func(m string) {
		m = strings.TrimSpace(m)
		if m != "" && !seen[m] {
			seen[m] = true
			machines = append(machines, m)
		}
	}

	for _, m := range opts.Machines {
		for _, part := range strings.Split(m, ",") {
			addMachine(part)
		}
	}

	if len(opts.Groups) > 0 {
		cfgGroups := loadConfiguredGroups()
		groupMap := make(map[string]GroupInfo, len(cfgGroups))
		for _, g := range cfgGroups {
			groupMap[strings.ToLower(g.Name)] = g
		}
		for _, rawName := range opts.Groups {
			for _, gName := range strings.Split(rawName, ",") {
				gName = strings.TrimSpace(gName)
				if gName == "" {
					continue
				}
				g, ok := groupMap[strings.ToLower(gName)]
				if !ok {
					return nil, "", 0, "", fmt.Errorf("unknown host group %q (define it under ya.groups.%s in config)", gName, gName)
				}
				for _, m := range g.Machines {
					addMachine(m)
				}
				if g.HostsCmd != "" {
					cmdHosts, cerr := RunHostsCmd(g.HostsCmd)
					if cerr != nil {
						return nil, "", 0, "", fmt.Errorf("group %q: %w", g.Name, cerr)
					}
					for _, m := range cmdHosts {
						addMachine(m)
					}
				}
				if g.HostsFile != "" {
					fileHosts, ferr := ReadHostsFile(g.HostsFile, opts.Stdin)
					if ferr != nil {
						return nil, "", 0, "", fmt.Errorf("group %q: %w", g.Name, ferr)
					}
					for _, m := range fileHosts {
						addMachine(m)
					}
				}
				if g.SSHConfig != "" && strings.ToLower(g.SSHConfig) != "false" {
					pat := g.SSHConfig
					if strings.ToLower(pat) == "true" {
						pat = "*"
					}
					cfgHosts, serr := DiscoverSSHConfigHosts(opts.SSHConfigFile, pat)
					if serr != nil {
						return nil, "", 0, "", fmt.Errorf("group %q ssh_config discovery: %w", g.Name, serr)
					}
					for _, m := range cfgHosts {
						addMachine(m)
					}
				}
				if groupUser == "" && g.User != "" {
					groupUser = g.User
				}
				if groupPort == 0 && g.Port > 0 {
					groupPort = g.Port
				}
				if groupKey == "" && g.Key != "" {
					groupKey = g.Key
				}
			}
		}
	}

	if opts.HostsCmd != "" {
		cmdHosts, cerr := RunHostsCmd(opts.HostsCmd)
		if cerr != nil {
			return nil, "", 0, "", cerr
		}
		for _, m := range cmdHosts {
			addMachine(m)
		}
	}

	if opts.HostsFile != "" {
		fileHosts, ferr := ReadHostsFile(opts.HostsFile, opts.Stdin)
		if ferr != nil {
			return nil, "", 0, "", ferr
		}
		for _, m := range fileHosts {
			addMachine(m)
		}
	}

	if opts.FromSSHConfig {
		cfgHosts, serr := DiscoverSSHConfigHosts(opts.SSHConfigFile, "*")
		if serr != nil {
			return nil, "", 0, "", serr
		}
		for _, m := range cfgHosts {
			addMachine(m)
		}
	}

	return machines, groupUser, groupPort, groupKey, nil
}
