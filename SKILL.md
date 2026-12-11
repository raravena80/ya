---
name: ya
description: Execute SSH commands and recursive SCP file/directory transfers across server fleets with structured JSON output, safety guardrails, and MCP server support.
---

# ya Skill Guide

`ya` is an agent-friendly parallel SSH command runner and recursive SCP file/directory copier with structured JSON output, output deduplication, canary rollouts, safety guardrails (`--read-only`, `--dry-run`), and a built-in Model Context Protocol (`ya mcp`) server.

## Quick Self-Discovery

```bash
ya schema
ya inventory
```

## Agent-First CLI Usage

```bash
# Dry-run SSH command across hosts matching glob pattern
ya ssh -c "uptime" -m web-1,web-2,db-1 -H "web-*" --dry-run -o json

# Read-only guardrail (blocks SCP transfers and destructive SSH commands)
ya ssh -c "df -h" -m 10.0.0.1,10.0.0.2 --read-only --dedupe --canary 1 -o json

# Recursive directory copy over SCP
ya scp -r --src ./config-dir --dst /etc/app -m 10.0.0.1,10.0.0.2
```

## Built-in MCP Server (`ya mcp`)

Register `ya` as an MCP server over `stdio`:

```json
{
  "mcpServers": {
    "ya": {
      "command": "ya",
      "args": ["mcp"]
    }
  }
}
```

Available MCP tools:
- `ya_ssh`: Run a shell command across hosts with glob filtering, deduplication, canary rollouts, and read-only guardrails.
- `ya_scp`: Copy a local file or directory (`recursive: true`) across multiple hosts over SCP.
- `ya_inventory`: Inspect configured default machines and settings from `~/.ya.yaml`.
