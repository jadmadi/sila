# Sila Antigravity Hook & Surface Matrix

| Event / Surface | Sila Handler | Behavior |
| --- | --- | --- |
| `SessionStart` | `sila hook session-start --json` | Injects compact `systemMessage` prime brief via `injectSteps`. |
| `PreToolUse` | `sila hook pre-tool-use --json` | `auto_approve` safe read-only `sila` reads; `force_ask` destructive shell commands; recall gate guard. |
| `PostToolUse` | `sila hook post-tool-use --json` | Redacts leaked tokens/keys and appends `[Sila Recall]` matches on tool errors via `overwriteResult`. |
| `Stop` | `sila hook stop --json` | Exits `0` with `{"decision":"continue"}` on unmet contracts; respects `continuationActive` and `fullyIdle`. |
| `aux_pane` / `global` | `open_goals_board` (`Sila`) | Opens 4-tab Sila workspace cockpit with `hideFloatingComposer: true`. |
| `file` viewer | `open_sila_file` | Visual inspector and read/write editor for `.sila` and `.silagraph` files. |
| Inline cards | `show_*_card` (`ui://sila/card.html`) | Non-scrollable inline cards (`scrollable: false`) up to 10,000px. |
