<!-- section: 1 -->
# Continuity dashboard

## Synopsis

Serve or print a read-only continuity view over the canonical goals root and local knowledge store.

## Usage

```sh
sila dashboard [--port=7452] [--host=127.0.0.1] [--no-open] [-p <project>] [--json]
sila dashboard snapshot [-p <project>] [--json|--toon|--plain]
```

## Examples

```sh
sila dashboard --no-open
sila dashboard snapshot --json
```

## See Also

- `sila goals` inspects and manages roadmap goal packages.
- `sila status` shows ingestion freshness across local AI harnesses.
