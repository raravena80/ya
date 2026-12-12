<p align="center">
  <img src="assets/logo.svg" alt="¡Ya! — Right Now Parallel SSH &amp; Recursive SCP" width="600">
</p>

<p align="center">
  <a href="https://github.com/raravena80/ya/actions/workflows/ci.yml"><img src="https://github.com/raravena80/ya/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://pkg.go.dev/github.com/raravena80/ya"><img src="https://pkg.go.dev/badge/github.com/raravena80/ya.svg" alt="Go Reference"></a>
  <a href="https://github.com/raravena80/ya/blob/main/go.mod"><img src="https://img.shields.io/github/go-mod/go-version/raravena80/ya" alt="Go Version"></a>
  <a href="https://github.com/raravena80/ya/tags"><img src="https://img.shields.io/github/v/tag/raravena80/ya?label=release" alt="Release"></a>
  <a href="https://github.com/raravena80/ya/actions/workflows/ci.yml"><img src="https://img.shields.io/badge/golangci--lint-passing-brightgreen" alt="golangci-lint"></a>
  <a href="https://modelcontextprotocol.io"><img src="https://img.shields.io/badge/MCP-stdio-blueviolet" alt="MCP"></a>
  <a href="https://raw.githubusercontent.com/raravena80/ya/main/LICENSE"><img src="https://img.shields.io/badge/license-Apache2.0-blue.svg" alt="Apache Licensed"></a>
</p>

`ya` (from Spanish ***¡Ya!*** — *"Right now!"*) is an **instant, agent-friendly parallel SSH command runner and recursive SCP file/directory copier** with structured JSON output, output deduplication, fleet drift diffing (`--diff`), host glob filtering, canary rollouts, safety guardrails (`--read-only`, `--dry-run`), and a built-in **Model Context Protocol (MCP)** server.

<p align="center">
  <img src="assets/demo.svg" alt="ya animated terminal demo" width="860">
</p>

## Features

- **Parallel SSH & Recursive SCP (`ya ssh`, `ya scp -r`)**: Execute shell commands or copy files and nested directories across server fleets concurrently.
- **Host Glob Filtering (`-H` / `--host`, `--host-exclude`)**: Target or exclude subsets of servers using wildcard patterns (`prod-*`, `*-backup-*`).
- **Agent Safety Guardrails & Drift Diffing**:
  - `--read-only`: Blocks SCP transfers and destructive SSH commands (`rm -rf`, `mkfs`, `reboot`, `systemctl stop/restart`, `kill`, firewall flushes) with `error_category: "policy_blocked"`.
  - `--dry-run` (`-n`): Previews target resolution and operations without opening remote connections.
  - `--canary N`: Runs on `N` canary hosts first and aborts the remaining fleet if any canary fails.
  - `--dedupe` & `--diff`: Groups identical host outputs into `unique_outputs` and computes a unified line diff for outlier hosts against the majority baseline.
- **Built-in MCP Server (`ya mcp`)**: Native JSON-RPC 2.0 MCP server over `stdio` exposing `ya_ssh`, `ya_scp`, and `ya_inventory`.

## Architecture

```mermaid
flowchart LR
    Actor["Human / AI Agent"] --> Ya["ya CLI or MCP Server (stdio)"]
    Ya --> Filter["Host Glob Filter (-H / --host-exclude)"]
    Filter --> Guard["Safety Guardrails (--read-only / --dry-run / --canary)"]
    Guard --> SSH["ya ssh: Parallel Command Execution"]
    Guard --> SCP["ya scp -r: Recursive File & Directory Sync"]
    SSH --> Diff["Output Deduplication & Drift Diff (--dedupe / --diff)"]
```

## Installation

```bash
# Homebrew (macOS & Linux)
brew install raravena80/tap/ya

# Go Install
go install github.com/raravena80/ya@latest
```

## Usage

```text
Ya runs commands or copies files or directories,
across multiple servers, using SSH or SCP

Usage:
  ya [command]

Available Commands:
  inventory   Output configured default machines and settings as JSON
  mcp         Start the built-in Model Context Protocol (MCP) server over stdio
  schema      Print machine-readable JSON schema and capabilities for AI agents
  scp         Copy files to multiple servers
  ssh         Run command across multiple servers

Flags:
  -s, --agentsock string       SSH agent socket file. If using SSH agent
      --canary int             Run on N canary hosts first; abort remaining if any canary fails
      --command-timeout int    Command execution timeout override in seconds
      --config string          config file (default is $HOME/.ya.yaml)
      --connect-timeout int    Connection timeout override in seconds
      --dedupe                 Group identical host outputs into unique_outputs in JSON mode
      --diff                   Compute unified drift diff for outlier host outputs against majority baseline
  -n, --dry-run                Preview operations without executing
      --from-ssh-config        Auto-discover concrete Host aliases from ~/.ssh/config
  -g, --group strings          Named host groups from config file (ya.groups.<name>)
  -h, --help                   help for ya
  -H, --host strings           Host patterns to match
      --host-exclude strings   Host patterns to exclude
      --hosts-cmd string       Shell command to dynamically discover target hosts (stdout newline/space/comma or JSON array)
      --hosts-file string      Read target hosts from file path or '-' for stdin
      --input-json string      Structured JSON payload overriding execution options
  -k, --key string             Ssh key to use for authentication, full path
  -m, --machines strings       Hosts to run command on
  -o, --output-format string   Output format: text, json, jsonl, yaml, table (default "text")
  -p, --port int               Ssh port to connect to (default 22)
  -P, --progress               Show progress indicators for file transfers
      --read-only              Block SCP transfers and destructive SSH commands
  -t, --timeout int            Timeout for connection (default 5)
  -a, --useagent               Use agent for authentication
  -u, --user string            User to run the command as
  -v, --verbose                Set verbose output
      --version                version for ya

Use "ya [command] --help" for more information about a command.
```

## Config (`~/.ya.yaml`)

```yaml
ya:
  user: ubuntu
  key: /Users/username/.ssh/id_ed25519
  useagent: true
  machines:
    - 172.1.1.1
    - 172.1.1.2
    - 172.1.1.3
  groups:
    prod-web:
      description: Production web servers
      user: deploy
      hosts:
        - web-01.prod
        - web-02.prod
    aws-api:
      description: Dynamically discovered AWS EC2 API fleet
      user: ubuntu
      hosts_cmd: "awsvm exec prod aws ec2 describe-instances --filters Name=tag:Role,Values=api Name=instance-state-name,Values=running --query 'Reservations[].Instances[].PrivateIpAddress' --output text"
    bastions:
      description: Auto-discovered bastion hosts from ~/.ssh/config
      ssh_config: "bastion-*"
  ssh:
    command: uptime
  scp:
    src: /Users/username/deploy
    dst: /opt/deploy
    recursive: true
```

## Examples

Run an SSH command across specific hosts:
```bash
$ ya ssh -c "mkdir -p /tmp/tmpdir" -m 172.2.2.2,172.2.3.2
```

Filter configured hosts by glob pattern with dry-run preview, or auto-discover from `~/.ssh/config` / dynamic commands:
```bash
$ ya ssh -c "systemctl status nginx" -H "web-*" --host-exclude "*-canary" --dry-run
$ ya ssh -c "uptime" --from-ssh-config -H "prod-*" --diff
$ ya ssh -c "df -h" --group aws-api -o json --dedupe
```

Copy a local file to multiple servers:
```bash
$ ya scp --src /tmp/tmpfile --dst /tmp/tmpfile2 -m 172.2.2.2,172.2.3.2
```

Recursively copy a directory across hosts:
```bash
$ ya scp -r --src /tmp/dir --dst /tmp -m host1,host2
```

Start the MCP server over `stdio` (in read-only mode):
```bash
$ ya mcp --read-only
```

## AI Agent Integration

Auto-register `ya` in Claude Code (`~/.claude.json`), Cursor (`~/.cursor/mcp.json`), and Antigravity with a single command:
```bash
$ ya mcp --install --read-only
```

See [SKILL.md](SKILL.md) for instructions on using `ya` from Claude Code, Antigravity, Codex, or any MCP-compatible client.

## Part of the Agent-Native Infrastructure Toolkit

| Tool | Description | Install |
| :--- | :--- | :--- |
| **[`ya`](https://github.com/raravena80/ya)** | Parallel SSH command runner and recursive SCP file/directory copier (`ya scp -r`) with glob filtering, drift diffing, and MCP server | `brew install raravena80/tap/ya` |
| **[`sshrunner`](https://github.com/raravena80/sshrunner)** | Parallel SSH command, script, and file runner with fleet drift diffing (`--diff`), ProxyJump bastion support, canary rollouts, and MCP server | `brew install raravena80/tap/sshrunner` |
| **[`awsvm`](https://github.com/raravena80/awsvm)** | AWS configuration & environment manager with `.awsvm` local overrides, safety guardrails, and MCP server | `brew install raravena80/tap/awsvm` |
| **[`gotestsshd`](https://github.com/raravena80/gotestsshd)** | Lightweight embeddable SSH and SCP server in Go with fault injection for integration testing | `go get github.com/raravena80/gotestsshd` |
