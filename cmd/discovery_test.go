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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/raravena80/ya/common"
	"github.com/spf13/viper"
)

func TestParseHostOutputAndSSHConfigDiscovery(t *testing.T) {
	defer viper.Reset()
	got := ParseHostOutput("# comment\nhost-01, host-02\nhost-03\thost-01\n")
	want := []string{"host-01", "host-02", "host-03"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseHostOutput() = %v, want %v", got, want)
	}

	gotJSON := ParseHostOutput(`["api-01", "api-02", "api-01"]`)
	wantJSON := []string{"api-01", "api-02"}
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Errorf("ParseHostOutput(JSON) = %v, want %v", gotJSON, wantJSON)
	}

	gotObj := ParseHostOutput(`[{"host":"db-01"},{"hostname":"db-02"},{"ip":"10.0.0.8"}]`)
	wantObj := []string{"db-01", "db-02", "10.0.0.8"}
	if !reflect.DeepEqual(gotObj, wantObj) {
		t.Errorf("ParseHostOutput(JSON objects) = %v, want %v", gotObj, wantObj)
	}

	tmpDir := t.TempDir()
	incDir := filepath.Join(tmpDir, "config.d")
	if err := os.MkdirAll(incDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incDir, "extra.conf"), []byte("Host db-01 db-02\n  User postgres\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sshCfg := filepath.Join(tmpDir, "config")
	if err := os.WriteFile(sshCfg, []byte("Include config.d/*.conf\nHost *\n  Port 22\nHost web-01 web-02 !web-bad\n  User ubuntu\n"), 0600); err != nil {
		t.Fatal(err)
	}

	sshHosts, err := DiscoverSSHConfigHosts(sshCfg, "")
	if err != nil {
		t.Fatalf("DiscoverSSHConfigHosts failed: %v", err)
	}
	wantSSH := []string{"db-01", "db-02", "web-01", "web-02"}
	if !reflect.DeepEqual(sshHosts, wantSSH) {
		t.Errorf("DiscoverSSHConfigHosts() = %v, want %v", sshHosts, wantSSH)
	}

	hostsFile := filepath.Join(tmpDir, "hosts.txt")
	if err := os.WriteFile(hostsFile, []byte("file-01\nfile-02 # comment\n"), 0600); err != nil {
		t.Fatal(err)
	}

	viper.Reset()
	viper.Set("ya.groups.prod.hosts_cmd", "printf 'cmd-01\\ncmd-02\\n'")
	viper.Set("ya.groups.prod.hosts_file", hostsFile)
	viper.Set("ya.groups.prod.ssh_config", "web-*")
	viper.Set("ya.groups.prod.user", "deploy")
	viper.Set("ya.groups.prod.port", 2222)

	resolved, u, p, _, err := ResolveDynamicTargets(DiscoveryOptions{
		Machines:      []string{"explicit-01"},
		Groups:        []string{"prod"},
		HostsCmd:      `echo '["extra-01"]'`,
		HostsFile:     "-",
		Stdin:         strings.NewReader("stdin-01\n"),
		SSHConfigFile: sshCfg,
	})
	if err != nil {
		t.Fatalf("ResolveDynamicTargets failed: %v", err)
	}
	if u != "deploy" || p != 2222 {
		t.Errorf("group overrides = (%q, %d), want (deploy, 2222)", u, p)
	}
	wantResolved := []string{"explicit-01", "cmd-01", "cmd-02", "file-01", "file-02", "web-01", "web-02", "extra-01", "stdin-01"}
	if !reflect.DeepEqual(resolved, wantResolved) {
		t.Errorf("ResolveDynamicTargets() = %v, want %v", resolved, wantResolved)
	}

	// Verify BuildCommonOptions picks up --input-json and dynamic groups
	viper.Set("ya.input-json", `{"groups":["prod"],"user":"override-user","port":2200,"read_only":true,"dry_run":true}`)
	optsFns := BuildCommonOptions()
	var built common.Options
	for _, fn := range optsFns {
		fn(&built)
	}
	if built.User != "deploy" && built.User != "override-user" {
		t.Errorf("unexpected built.User: %q", built.User)
	}
	if !built.ReadOnly || !built.DryRun {
		t.Errorf("expected ReadOnly and DryRun to be true")
	}
}

func TestDynamicDiscoveryFailures(t *testing.T) {
	defer viper.Reset()

	// 1. Non-zero exit code with stderr
	_, _, _, _, err := ResolveDynamicTargets(DiscoveryOptions{
		HostsCmd: "echo 'Tailscale daemon not running' >&2; exit 1",
	})
	if err == nil || !strings.Contains(err.Error(), "Tailscale daemon not running") {
		t.Errorf("expected error with stderr 'Tailscale daemon not running', got: %v", err)
	}

	// 2. Pipeline failure caught by pipefail
	_, _, _, _, err = ResolveDynamicTargets(DiscoveryOptions{
		HostsCmd: "sh -c 'echo ec2-auth-failed >&2; exit 1' | cat",
	})
	if err == nil || !strings.Contains(err.Error(), "ec2-auth-failed") {
		t.Errorf("expected pipeline failure error containing 'ec2-auth-failed', got: %v", err)
	}

	// 3. Command exits 0 but returns no hosts
	_, _, _, _, err = ResolveDynamicTargets(DiscoveryOptions{
		HostsCmd: "printf '# empty\\n'",
	})
	if err == nil || !strings.Contains(err.Error(), "returned no hosts") {
		t.Errorf("expected 'returned no hosts' error, got: %v", err)
	}

	// 4. BuildCommonOptionsE and sshCmd.Run catch failed group hosts_cmd
	viper.Reset()
	viper.Set("ya.groups.badgroup.hosts_cmd", "echo 'badgroup-err' >&2; exit 1")
	viper.Set("ya.groups_selected", []string{"badgroup"})
	if _, err := BuildCommonOptionsE(); err == nil || !strings.Contains(err.Error(), "badgroup-err") {
		t.Errorf("expected BuildCommonOptionsE error containing 'badgroup-err', got: %v", err)
	}

	origExit := exitFunc
	origPrintln := printlnFunc
	defer func() {
		exitFunc = origExit
		printlnFunc = origPrintln
	}()

	exitCode := 0
	var printed []string
	exitFunc = func(code int) { exitCode = code }
	printlnFunc = func(a ...any) (int, error) {
		printed = append(printed, "printed")
		return 0, nil
	}

	viper.Set("ya.output-format", "json")
	sshCmd.Run(sshCmd, []string{})
	if exitCode != 1 || len(printed) == 0 {
		t.Errorf("expected sshCmd.Run to exit(1) on discovery failure, got exitCode=%d", exitCode)
	}
}
