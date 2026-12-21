<!-- section: 1 -->
# Session handoff

## Synopsis

Persist progress and open items for the next session, and clean up stale work.

## Usage

```sh
sila handoff "summary" --open="next task"
sila handoff list --all-projects
sila handoff resolve --all [--project=<id>] [--branch=<name>] [--stale] [--dry-run]
sila handoff prune [--project=<id>] [--branch=<name>] [--dry-run]
```

## Examples

```sh
sila handoff "summary" --open="next task"
sila handoff list --all-projects
sila handoff resolve <id>
sila handoff resolve --all --stale --dry-run
sila handoff prune
```

## See Also

- `sila man` lists every topic in this section.
