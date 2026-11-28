package agents

import "strings"

// EnsureInstructionAlias links a missing AGENTS.md or CLAUDE.md to the sibling
// file that already exists. It reuses EnsureRuleFileSymlinkParity so prime and
// MCP priming share the same safety checks: a regular file is never replaced,
// both-regular is reported as drift, and a cycle-forming link is refused.
//
// The returned value is "CLAUDE.md -> AGENTS.md" or "AGENTS.md -> CLAUDE.md"
// when a link was created, "drift" when both names are regular files, and ""
// when nothing changed.
func EnsureInstructionAlias(repoRoot string) (string, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return "", nil
	}
	action, link, err := EnsureRuleFileSymlinkParity(repoRoot, false)
	if err != nil {
		return "", err
	}
	switch action {
	case "linked":
		return link, nil
	case "drift":
		return "drift", nil
	default:
		return "", nil
	}
}
