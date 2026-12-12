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
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// exitFunc is a function that exits the program.
// In production, this is os.Exit, but can be replaced for testing.
var exitFunc = os.Exit

// printfFunc is a function that prints to stdout.
// In production, this is fmt.Printf, but can be replaced for testing.
var printfFunc = fmt.Printf

// printlnFunc is a function that prints to stdout with a newline.
// In production, this is fmt.Println, but can be replaced for testing.
var printlnFunc = fmt.Println

var (
	cfgFile        string
	user           string
	key            string
	port           int
	timeout        int
	connectTimeout int
	commandTimeout int
	agentsock      string
	machines       []string
	groups         []string
	hostsCmd       string
	hostsFile      string
	fromSSHConfig  bool
	sshConfigFile  string
	Version        string
	Gitcommit      string
	outputFormat   string
	dryRun         bool
	readOnly       bool
	dedupe         bool
	diff           bool
	canary         int
	inputJSON      string
	hostPatterns   []string
	hostExcludes   []string
	showProgress   bool
)

// RootCmd represents the base command when called without any subcommands
var RootCmd = &cobra.Command{
	Use:   "ya",
	Short: "Ya runs commands or copies files across multiple servers",
	Long: `Ya runs commands or copies files or directories,
across multiple servers, using SSH or SCP`,
	Version: fmt.Sprintf("%v\ncommit %v", Version, Gitcommit),
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	if err := RootCmd.Execute(); err != nil {
		_, _ = printlnFunc(err)
		exitFunc(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)

	curUser := os.Getenv("LOGNAME")
	home := os.Getenv("HOME")
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			_, _ = printfFunc("Error: could not determine home directory: %v\n", err)
			exitFunc(1)
		}
	}
	sshKey := home + "/.ssh/id_rsa"

	// Persistent flags
	RootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.ya.yaml)")
	RootCmd.PersistentFlags().StringSliceVarP(&machines, "machines", "m", []string{}, "Hosts to run command on")
	_ = viper.BindPFlag("ya.machines", RootCmd.PersistentFlags().Lookup("machines"))
	RootCmd.PersistentFlags().StringSliceVarP(&groups, "group", "g", []string{}, "Named host groups from config file (ya.groups.<name>)")
	_ = viper.BindPFlag("ya.groups_selected", RootCmd.PersistentFlags().Lookup("group"))
	RootCmd.PersistentFlags().StringVar(&hostsCmd, "hosts-cmd", "", "Shell command to dynamically discover target hosts (stdout newline/space/comma or JSON array)")
	_ = viper.BindPFlag("ya.hosts_cmd", RootCmd.PersistentFlags().Lookup("hosts-cmd"))
	RootCmd.PersistentFlags().StringVar(&hostsFile, "hosts-file", "", "Read target hosts from file path or '-' for stdin")
	_ = viper.BindPFlag("ya.hosts_file", RootCmd.PersistentFlags().Lookup("hosts-file"))
	RootCmd.PersistentFlags().BoolVar(&fromSSHConfig, "from-ssh-config", false, "Auto-discover concrete Host aliases from ~/.ssh/config")
	_ = viper.BindPFlag("ya.from_ssh_config", RootCmd.PersistentFlags().Lookup("from-ssh-config"))
	RootCmd.PersistentFlags().StringVar(&sshConfigFile, "ssh-config", "", "Path to OpenSSH config file (defaults to ~/.ssh/config)")
	_ = viper.BindPFlag("ya.ssh_config", RootCmd.PersistentFlags().Lookup("ssh-config"))
	RootCmd.PersistentFlags().IntVarP(&port, "port", "p", 22, "Ssh port to connect to")
	_ = viper.BindPFlag("ya.port", RootCmd.PersistentFlags().Lookup("port"))
	RootCmd.PersistentFlags().StringVarP(&user, "user", "u", curUser, "User to run the command as")
	_ = viper.BindPFlag("ya.user", RootCmd.PersistentFlags().Lookup("user"))
	RootCmd.PersistentFlags().StringVarP(&key, "key", "k", sshKey, "Ssh key to use for authentication, full path")
	_ = viper.BindPFlag("ya.key", RootCmd.PersistentFlags().Lookup("key"))
	RootCmd.PersistentFlags().BoolP("useagent", "a", false, "Use agent for authentication")
	_ = viper.BindPFlag("ya.useagent", RootCmd.PersistentFlags().Lookup("useagent"))
	RootCmd.PersistentFlags().IntVarP(&timeout, "timeout", "t", 5, "Timeout for connection")
	_ = viper.BindPFlag("ya.timeout", RootCmd.PersistentFlags().Lookup("timeout"))
	RootCmd.PersistentFlags().StringVarP(&agentsock, "agentsock", "s", os.Getenv("SSH_AUTH_SOCK"), "SSH agent socket file. If using SSH agent")
	_ = viper.BindPFlag("ya.agentsock", RootCmd.PersistentFlags().Lookup("agentsock"))
	RootCmd.PersistentFlags().BoolP("verbose", "v", false, "Set verbose output")
	_ = viper.BindPFlag("ya.verbose", RootCmd.PersistentFlags().Lookup("verbose"))
	RootCmd.PersistentFlags().IntVar(&connectTimeout, "connect-timeout", 0, "Connection timeout override in seconds")
	_ = viper.BindPFlag("ya.connect-timeout", RootCmd.PersistentFlags().Lookup("connect-timeout"))
	RootCmd.PersistentFlags().IntVar(&commandTimeout, "command-timeout", 0, "Command execution timeout override in seconds")
	_ = viper.BindPFlag("ya.command-timeout", RootCmd.PersistentFlags().Lookup("command-timeout"))
	RootCmd.PersistentFlags().StringVarP(&outputFormat, "output-format", "o", "text", "Output format: text, json, jsonl, yaml, table")
	_ = viper.BindPFlag("ya.output-format", RootCmd.PersistentFlags().Lookup("output-format"))
	RootCmd.PersistentFlags().BoolVarP(&dryRun, "dry-run", "n", false, "Preview operations without executing")
	_ = viper.BindPFlag("ya.dry-run", RootCmd.PersistentFlags().Lookup("dry-run"))
	RootCmd.PersistentFlags().BoolVar(&readOnly, "read-only", false, "Block SCP transfers and destructive SSH commands")
	_ = viper.BindPFlag("ya.read-only", RootCmd.PersistentFlags().Lookup("read-only"))
	RootCmd.PersistentFlags().BoolVar(&dedupe, "dedupe", false, "Group identical host outputs into unique_outputs in JSON mode")
	_ = viper.BindPFlag("ya.dedupe", RootCmd.PersistentFlags().Lookup("dedupe"))
	RootCmd.PersistentFlags().BoolVar(&diff, "diff", false, "Compute unified drift diff for outlier host outputs against majority baseline")
	_ = viper.BindPFlag("ya.diff", RootCmd.PersistentFlags().Lookup("diff"))
	RootCmd.PersistentFlags().IntVar(&canary, "canary", 0, "Run on N canary hosts first; abort remaining if any canary fails")
	_ = viper.BindPFlag("ya.canary", RootCmd.PersistentFlags().Lookup("canary"))
	RootCmd.PersistentFlags().StringVar(&inputJSON, "input-json", "", "Structured JSON payload overriding execution options")
	_ = viper.BindPFlag("ya.input-json", RootCmd.PersistentFlags().Lookup("input-json"))
	RootCmd.PersistentFlags().StringSliceVarP(&hostPatterns, "host", "H", []string{}, "Host patterns to match")
	_ = viper.BindPFlag("ya.host-patterns", RootCmd.PersistentFlags().Lookup("host"))
	RootCmd.PersistentFlags().StringSliceVar(&hostExcludes, "host-exclude", []string{}, "Host patterns to exclude")
	_ = viper.BindPFlag("ya.host-excludes", RootCmd.PersistentFlags().Lookup("host-exclude"))
	RootCmd.PersistentFlags().BoolVarP(&showProgress, "progress", "P", false, "Show progress indicators for file transfers")
	_ = viper.BindPFlag("ya.show-progress", RootCmd.PersistentFlags().Lookup("progress"))

}

// initConfig reads in config file and ENV variables if set.
func initConfig() {
	if cfgFile != "" {
		// Use config file from the flag.
		viper.SetConfigFile(cfgFile)
	} else {
		// Find home directory.
		home, err := os.UserHomeDir()
		if err != nil {
			_, _ = printlnFunc(err)
			exitFunc(1)
		}

		// Search config in home directory with name ".ya" (without extension).
		viper.AddConfigPath(home)
		viper.SetConfigName(".ya")
	}

	viper.AutomaticEnv() // read in environment variables that match

	// If a config file is found, read it in.
	if err := viper.ReadInConfig(); err == nil {
		if viper.GetString("ya.output-format") == "text" {
			_, _ = printlnFunc("Using config file:", viper.ConfigFileUsed())
		}
	}
}
