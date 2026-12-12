// Copyright © 2017 Ricardo Aravena <raravena80@gmail.com>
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
	"encoding/json"
	"fmt"
	"os"

	"github.com/raravena80/ya/common"
	"github.com/spf13/viper"
)

// BuildCommonOptions constructs the common options shared between SSH and SCP commands
// from the viper configuration. It returns a slice of option functions that can be
// applied to the Options struct.
func BuildCommonOptions() []func(*common.Options) {
	opts, _ := BuildCommonOptionsE()
	return opts
}

func handleCLIError(err error) {
	outFmt := viper.GetString("ya.output-format")
	if outFmt == "json" || outFmt == "jsonl" {
		b, _ := json.Marshal(map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		_, _ = printlnFunc(string(b))
	} else {
		_, _ = printlnFunc("Error:", err)
	}
	exitFunc(1)
}

// BuildCommonOptionsE constructs the common options shared between SSH and SCP commands
// and returns an error if dynamic host discovery or --input-json parsing fails.
func BuildCommonOptionsE() ([]func(*common.Options), error) {
	var options []func(*common.Options)

	mList := viper.GetStringSlice("ya.machines")
	gList := viper.GetStringSlice("ya.groups_selected")
	hCmd := viper.GetString("ya.hosts_cmd")
	hFile := viper.GetString("ya.hosts_file")
	fromSSHCfg := viper.GetBool("ya.from_ssh_config")
	sshCfg := viper.GetString("ya.ssh_config")

	u := viper.GetString("ya.user")
	p := viper.GetInt("ya.port")
	k := viper.GetString("ya.key")
	useAg := viper.GetBool("ya.useagent")
	tSec := viper.GetInt("ya.timeout")
	dryRun := viper.GetBool("ya.dry-run")
	readOnly := viper.GetBool("ya.read-only")
	dedupe := viper.GetBool("ya.dedupe")
	diff := viper.GetBool("ya.diff")
	canary := viper.GetInt("ya.canary")
	patterns := viper.GetStringSlice("ya.host-patterns")
	excludes := viper.GetStringSlice("ya.host-excludes")

	if rawJSON := viper.GetString("ya.input-json"); rawJSON != "" {
		var payload InputPayload
		if err := json.Unmarshal([]byte(rawJSON), &payload); err != nil {
			return nil, fmt.Errorf("invalid --input-json payload: %w", err)
		}
		if len(payload.Machines) > 0 {
			mList = payload.Machines
		}
		if len(payload.Groups) > 0 {
			gList = payload.Groups
		}
		if payload.HostsCmd != "" {
			hCmd = payload.HostsCmd
		}
		if payload.HostsFile != "" {
			hFile = payload.HostsFile
		}
		if payload.FromSSHConfig != nil {
			fromSSHCfg = *payload.FromSSHConfig
		}
		if len(payload.HostPatterns) > 0 {
			patterns = payload.HostPatterns
		}
		if len(payload.HostExcludes) > 0 {
			excludes = payload.HostExcludes
		}
		if payload.User != "" {
			u = payload.User
		}
		if payload.Port > 0 {
			p = payload.Port
		}
		if payload.Key != "" {
			k = payload.Key
		}
		if payload.UseAgent != nil {
			useAg = *payload.UseAgent
		}
		if payload.Timeout > 0 {
			tSec = payload.Timeout
		}
		if payload.Dedupe != nil {
			dedupe = *payload.Dedupe
		}
		if payload.ReadOnly != nil {
			readOnly = *payload.ReadOnly
		}
		if payload.DryRun != nil {
			dryRun = *payload.DryRun
		}
		if payload.Canary > 0 {
			canary = payload.Canary
		}
	}

	if len(gList) > 0 || hCmd != "" || hFile != "" || fromSSHCfg {
		resolved, gUser, gPort, gKey, err := ResolveDynamicTargets(DiscoveryOptions{
			Machines:      mList,
			Groups:        gList,
			HostsCmd:      hCmd,
			HostsFile:     hFile,
			FromSSHConfig: fromSSHCfg,
			SSHConfigFile: sshCfg,
			Stdin:         os.Stdin,
		})
		if err != nil {
			return nil, err
		}
		mList = resolved
		if gUser != "" {
			u = gUser
		}
		if gPort > 0 {
			p = gPort
		}
		if gKey != "" {
			k = gKey
		}
	}

	options = append(options,
		common.SetMachines(mList),
		common.SetUser(u),
		common.SetPort(p),
		common.SetKey(k),
		common.SetUseAgent(useAg),
		common.SetTimeout(tSec),
	)

	// Optional timeout overrides
	if ct := viper.GetInt("ya.connect-timeout"); ct > 0 {
		options = append(options, common.SetConnectTimeout(ct))
	}
	if ct := viper.GetInt("ya.command-timeout"); ct > 0 {
		options = append(options, common.SetCommandTimeout(ct))
	}

	// Output format
	if fmtStr := viper.GetString("ya.output-format"); fmtStr != "" {
		options = append(options, common.SetOutputFormat(fmtStr))
	}

	if dryRun {
		options = append(options, common.SetDryRun(true))
	}
	if readOnly {
		options = append(options, common.SetReadOnly(true))
	}
	if dedupe {
		options = append(options, common.SetDedupe(true))
	}
	if diff {
		options = append(options, common.SetDiff(true))
	}
	if canary > 0 {
		options = append(options, common.SetCanary(canary))
	}
	if len(patterns) > 0 {
		options = append(options, common.SetHostPatterns(patterns))
	}
	if len(excludes) > 0 {
		options = append(options, common.SetHostExcludes(excludes))
	}

	// Progress indicators
	if viper.GetBool("ya.show-progress") {
		options = append(options, common.SetShowProgress(true))
	}

	return options, nil
}
