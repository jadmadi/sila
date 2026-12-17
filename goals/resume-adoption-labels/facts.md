# Facts: Separate scripted checks from real adoption evidence

## Purpose & Architectural Intent
A scripted first-tool match cannot establish independent agent behavior.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

ScriptedAgent returns ExpectedFirstTool after validating trigger surfaces. Live calls are a separate measurement.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/adoption/eval.go`  `func ScriptedAgent(c AdoptionCase, mapping SurfaceMapping, rulebook, salamText, skillText string, skillPresent bool, exposedTools map[string]mcp.Tool) (string, []string) {`
