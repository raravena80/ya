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

package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/raravena80/ya/common"
	"golang.org/x/crypto/ssh"
)

// RunSummary summarizes fleet execution metrics.
type RunSummary struct {
	Total             int   `json:"total"`
	Succeeded         int   `json:"succeeded"`
	Failed            int   `json:"failed"`
	Skipped           int   `json:"skipped"`
	UniqueOutputCount int   `json:"unique_output_count,omitempty"`
	DurationMs        int64 `json:"duration_ms"`
	DryRun            bool  `json:"dry_run"`
	ReadOnly          bool  `json:"read_only"`
	CanaryCount       int   `json:"canary_count,omitempty"`
}

// UniqueOutput groups hosts that produced identical stdout/error output.
type UniqueOutput struct {
	Fingerprint string   `json:"fingerprint"`
	Count       int      `json:"count"`
	Hosts       []string `json:"hosts"`
	OK          bool     `json:"ok"`
	Stdout      string   `json:"stdout,omitempty"`
	Error       string   `json:"error,omitempty"`
	Diff        string   `json:"diff,omitempty"`
}

// HostResult represents the outcome of an SSH/SCP operation on a single target host.
type HostResult struct {
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Op            string `json:"op"`
	OK            bool   `json:"ok"`
	Skipped       bool   `json:"skipped,omitempty"`
	DryRun        bool   `json:"dry_run,omitempty"`
	Stdout        string `json:"stdout,omitempty"`
	DurationMs    int64  `json:"duration_ms"`
	Error         string `json:"error,omitempty"`
	ErrorCategory string `json:"error_category,omitempty"`
}

// RunReport is the structured envelope returned for agent-first CLI and MCP executions.
type RunReport struct {
	OK            bool           `json:"ok"`
	Op            string         `json:"op"`
	Command       string         `json:"command,omitempty"`
	Source        string         `json:"source,omitempty"`
	Destination   string         `json:"destination,omitempty"`
	Recursive     bool           `json:"recursive,omitempty"`
	User          string         `json:"user,omitempty"`
	Error         string         `json:"error,omitempty"`
	Summary       RunSummary     `json:"summary"`
	UniqueOutputs []UniqueOutput `json:"unique_outputs,omitempty"`
	Results       []HostResult   `json:"results"`
}

var destructiveCmdPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\brm\s+(-[a-zA-Z]*r[a-zA-Z]*f|-[a-zA-Z]*f[a-zA-Z]*r)\b`),
	regexp.MustCompile(`(?i)\b(mkfs|fdisk|parted|wipefs|dd\s+if=)\b`),
	regexp.MustCompile(`(?i)\b(reboot|shutdown|poweroff|halt|init\s+[06])\b`),
	regexp.MustCompile(`(?i)\bsystemctl\s+(stop|restart|disable|mask|kill)\b`),
	regexp.MustCompile(`(?i)\b(kill|killall|pkill)\b`),
	regexp.MustCompile(`(?i)\b(iptables\s+-F|ufw\s+disable)\b`),
	regexp.MustCompile(`(?i)\b(apt(-get)?|yum|dnf|apk)\s+(remove|purge|erase)\b`),
}

// IsDestructiveCommand checks if a shell command matches known destructive patterns.
func IsDestructiveCommand(cmd string) (bool, string) {
	for _, re := range destructiveCmdPatterns {
		if m := re.FindString(cmd); m != "" {
			return true, fmt.Sprintf("command matches destructive pattern %q", strings.TrimSpace(m))
		}
	}
	return false, ""
}

func classifyErr(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "policy_blocked") || strings.Contains(msg, "read-only"):
		return "policy_blocked"
	case strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "no supported methods remain"):
		return "auth_failed"
	case strings.Contains(msg, "knownhosts") || strings.Contains(msg, "host key"):
		return "host_key_mismatch"
	case strings.Contains(msg, "connection refused"):
		return "connection_refused"
	case strings.Contains(msg, "no such host") || strings.Contains(msg, "network is unreachable") || strings.Contains(msg, "no route to host"):
		return "host_unreachable"
	case strings.Contains(msg, "i/o timeout") || strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "timed out"):
		return "timeout"
	case strings.Contains(msg, "path traversal") || strings.Contains(msg, "not a regular file") || strings.Contains(msg, "no such file"):
		return "validation_error"
	default:
		return "command_failed"
	}
}

// ExecuteReport runs an SSH or SCP operation across configured targets and returns a structured RunReport.
func ExecuteReport(ctx context.Context, options ...func(*common.Options)) RunReport {
	start := time.Now()
	opt := common.Options{
		Port:    22,
		Timeout: 5,
		Op:      "ssh",
	}
	for _, option := range options {
		option(&opt)
	}

	machines := filterHosts(opt.Machines, opt.HostPatterns, opt.HostExcludes)
	rep := RunReport{
		OK:          true,
		Op:          opt.Op,
		Command:     opt.Cmd,
		Source:      opt.Src,
		Destination: opt.Dst,
		Recursive:   opt.IsRecursive,
		User:        opt.User,
		Summary: RunSummary{
			Total:       len(machines),
			DryRun:      opt.DryRun,
			ReadOnly:    opt.ReadOnly,
			CanaryCount: opt.Canary,
		},
		Results: make([]HostResult, 0, len(machines)),
	}

	if len(machines) == 0 {
		rep.OK = false
		rep.Error = "no target machines matched"
		rep.Summary.DurationMs = time.Since(start).Milliseconds()
		return rep
	}

	// Enforce --read-only policy
	if opt.ReadOnly {
		var blockReason string
		if opt.Op == "scp" {
			blockReason = "scp file transfer is blocked in --read-only mode"
		} else if blocked, reason := IsDestructiveCommand(opt.Cmd); blocked {
			blockReason = reason + " (blocked in --read-only mode)"
		}
		if blockReason != "" {
			rep.OK = false
			rep.Error = blockReason
			for _, m := range machines {
				rep.Results = append(rep.Results, HostResult{
					Host:          m,
					Port:          opt.Port,
					Op:            opt.Op,
					OK:            false,
					Error:         blockReason,
					ErrorCategory: "policy_blocked",
				})
			}
			rep.Summary.Failed = len(machines)
			rep.Summary.DurationMs = time.Since(start).Milliseconds()
			return rep
		}
	}

	// Handle dry-run mode
	if opt.DryRun {
		for _, m := range machines {
			var msg string
			if opt.Op == "scp" {
				if opt.IsRecursive {
					msg = fmt.Sprintf("DRY-RUN: Would copy (recursive) %s to %s:%s", opt.Src, m, opt.Dst)
				} else {
					msg = fmt.Sprintf("DRY-RUN: Would copy %s to %s:%s", opt.Src, m, opt.Dst)
				}
			} else {
				msg = fmt.Sprintf("DRY-RUN: Would execute on %s: %s", m, opt.Cmd)
			}
			rep.Results = append(rep.Results, HostResult{
				Host:   m,
				Port:   opt.Port,
				Op:     opt.Op,
				OK:     true,
				DryRun: true,
				Stdout: msg,
			})
		}
		rep.Summary.Succeeded = len(machines)
		rep.Summary.DurationMs = time.Since(start).Milliseconds()
		if opt.Dedupe || opt.Diff {
			rep.UniqueOutputs = buildUniqueOutputs(rep.Results, opt.Diff)
			rep.Summary.UniqueOutputCount = len(rep.UniqueOutputs)
		}
		return rep
	}

	var connectTimeout time.Duration
	if opt.ConnectTimeout != nil && *opt.ConnectTimeout > 0 {
		connectTimeout = time.Duration(*opt.ConnectTimeout) * time.Second
	} else {
		connectTimeout = time.Duration(opt.Timeout) * time.Second
	}

	sshAuth := []ssh.AuthMethod{
		ssh.PublicKeys(common.MakeKeyring(
			opt.Key,
			opt.AgentSock,
			opt.UseAgent)...),
	}
	config := &ssh.ClientConfig{
		User:            opt.User,
		Auth:            sshAuth,
		HostKeyCallback: getHostKeyCallback(opt),
		Timeout:         connectTimeout,
	}

	var execFunc execFuncType = executeCmd
	if opt.Op == "scp" {
		execFunc = executeCopy
	}

	runBatch := func(batch []string) ([]HostResult, bool) {
		batchResults := make([]HostResult, len(batch))
		var wg sync.WaitGroup
		allOK := true
		var mu sync.Mutex

		for i, host := range batch {
			wg.Add(1)
			go func(idx int, hostname string) {
				defer wg.Done()
				hStart := time.Now()
				select {
				case <-ctx.Done():
					batchResults[idx] = HostResult{
						Host:          hostname,
						Port:          opt.Port,
						Op:            opt.Op,
						OK:            false,
						DurationMs:    time.Since(hStart).Milliseconds(),
						Error:         ctx.Err().Error(),
						ErrorCategory: "timeout",
					}
					mu.Lock()
					allOK = false
					mu.Unlock()
					return
				default:
				}

				raw := execFunc(opt, hostname, config)
				prefix := hostname + ":\n"
				stdout := strings.TrimPrefix(raw.result, prefix)
				hr := HostResult{
					Host:       hostname,
					Port:       opt.Port,
					Op:         opt.Op,
					OK:         raw.err == nil,
					Stdout:     stdout,
					DurationMs: time.Since(hStart).Milliseconds(),
				}
				if raw.err != nil {
					hr.Error = raw.err.Error()
					hr.ErrorCategory = classifyErr(raw.err)
					mu.Lock()
					allOK = false
					mu.Unlock()
				}
				batchResults[idx] = hr
			}(i, host)
		}
		wg.Wait()
		return batchResults, allOK
	}

	canaryCount := opt.Canary
	if canaryCount > 0 && canaryCount < len(machines) {
		canaries := machines[:canaryCount]
		rest := machines[canaryCount:]
		cRes, cOK := runBatch(canaries)
		rep.Results = append(rep.Results, cRes...)
		if !cOK {
			for _, m := range rest {
				rep.Results = append(rep.Results, HostResult{
					Host:          m,
					Port:          opt.Port,
					Op:            opt.Op,
					OK:            false,
					Skipped:       true,
					Error:         "aborted because canary host failed",
					ErrorCategory: "skipped_canary_failed",
				})
			}
		} else {
			rRes, _ := runBatch(rest)
			rep.Results = append(rep.Results, rRes...)
		}
	} else {
		allRes, _ := runBatch(machines)
		rep.Results = append(rep.Results, allRes...)
	}

	for _, r := range rep.Results {
		if r.Skipped {
			rep.Summary.Skipped++
			rep.OK = false
		} else if r.OK {
			rep.Summary.Succeeded++
		} else {
			rep.Summary.Failed++
			rep.OK = false
		}
	}

	if opt.Dedupe || opt.Diff {
		rep.UniqueOutputs = buildUniqueOutputs(rep.Results, opt.Diff)
		rep.Summary.UniqueOutputCount = len(rep.UniqueOutputs)
	}

	rep.Summary.DurationMs = time.Since(start).Milliseconds()
	return rep
}

func splitLines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func computeSimpleDiff(baseLabel, targetLabel string, baseLines, targetLines []string) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "--- %s\n+++ %s\n", baseLabel, targetLabel)
	n, m := len(baseLines), len(targetLines)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if baseLines[i] == targetLines[j] {
				dp[i][j] = 1 + dp[i+1][j+1]
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		if i < n && j < m && baseLines[i] == targetLines[j] {
			_, _ = fmt.Fprintf(&b, " %s\n", baseLines[i])
			i++
			j++
		} else if j < m && (i == n || dp[i][j+1] >= dp[i+1][j]) {
			_, _ = fmt.Fprintf(&b, "+%s\n", targetLines[j])
			j++
		} else {
			_, _ = fmt.Fprintf(&b, "-%s\n", baseLines[i])
			i++
		}
	}
	return b.String()
}

func buildUniqueOutputs(results []HostResult, withDiff bool) []UniqueOutput {
	type group struct {
		uo UniqueOutput
	}
	var order []string
	groups := make(map[string]*group)

	for _, r := range results {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%t|%s|%s", r.OK, r.Stdout, r.Error)))
		fp := hex.EncodeToString(sum[:8])
		g, exists := groups[fp]
		if !exists {
			g = &group{
				uo: UniqueOutput{
					Fingerprint: fp,
					OK:          r.OK,
					Stdout:      r.Stdout,
					Error:       r.Error,
				},
			}
			groups[fp] = g
			order = append(order, fp)
		}
		g.uo.Count++
		g.uo.Hosts = append(g.uo.Hosts, r.Host)
	}

	out := make([]UniqueOutput, 0, len(order))
	for _, fp := range order {
		out = append(out, groups[fp].uo)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Count > out[j].Count
	})
	if withDiff && len(out) > 1 {
		baseLines := splitLines(out[0].Stdout)
		baseLabel := fmt.Sprintf("baseline (%d hosts: %s)", out[0].Count, strings.Join(out[0].Hosts, ","))
		for i := 1; i < len(out); i++ {
			outLabel := fmt.Sprintf("outlier (%d hosts: %s)", out[i].Count, strings.Join(out[i].Hosts, ","))
			out[i].Diff = computeSimpleDiff(baseLabel, outLabel, baseLines, splitLines(out[i].Stdout))
		}
	}
	return out
}
