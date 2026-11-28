<!-- section: 1 -->
# Local daemon

## Synopsis

Run one store and proxy MCP frames.

## Usage

```sh
sila daemon start|stop|restart|status [--foreground] [--socket=<path>] [--db=<path>]
sila restart [--socket=<path>] [--db=<path>] [--dry-run] [--force] [--json]
```

## Examples

```sh
sila daemon start
sila daemon restart --json
sila restart
sila restart --dry-run --json
```

## Restart

`restart` stops the daemon through its Unix socket, waits for the old process
to exit, and starts a new one on the same socket and store. It uses the
daemon pid file for the old pid. `--dry-run` previews the result without
changing state. `--force` sends SIGTERM only to the pid in the daemon pid
file, after ownership and command-line verification. It never kills processes
by name.

## See Also

- `sila man` lists every topic in this section.
