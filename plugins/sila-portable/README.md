# Sila Portable Plugin (Agent Plugins 1.1.0)

Portable cross-client distribution of Sila following the
[Agent Plugins 1.1.0 specification](https://agent-plugins.org/specification),
paired with an Antigravity MCP overlay (`com.google.antigravity/mcp_config.json`)
for eager tool loading and timeouts.

Use `plugins/sila` when you want Antigravity-native features (auto-approve
reads, PostToolUse secret redaction via `overwriteResult`, scheduled `agentapi`
sidecars, custom agents, and rules). Use `plugins/sila-portable` when sharing a
single plugin package across multiple Agent-Plugins-compatible harnesses.
