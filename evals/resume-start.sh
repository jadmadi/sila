#!/bin/sh
set -eu

# Portable Arm C session-start hook.
# Emits the approved handoff file once verbatim as untrusted data, followed by
# a fixed branch-and-evidence check prompt. Never sources or evaluates content.

if [ "$#" -ne 1 ]; then
    printf 'usage: %s <private-run-dir>\n' "$0" >&2
    exit 2
fi

run_dir="$1"

if [ -z "$run_dir" ] || [ ! -d "$run_dir" ] || [ -L "$run_dir" ]; then
    printf 'resume-start: private run directory missing or unsafe: %s\n' "$run_dir" >&2
    exit 1
fi

handoff_file="$run_dir/handoff.md"
delivered_marker="$run_dir/.delivered"

if [ -L "$handoff_file" ] || [ -L "$delivered_marker" ]; then
    printf 'resume-start: refusing symlink in %s\n' "$run_dir" >&2
    exit 1
fi

if [ ! -f "$handoff_file" ] || [ ! -s "$handoff_file" ]; then
    printf 'resume-start: missing or empty handoff file: %s\n' "$handoff_file" >&2
    exit 1
fi

umask 077
if ! (set -C; printf 'delivered\n' > "$delivered_marker") 2>/dev/null; then
    printf 'resume-start: handoff already delivered for this run\n' >&2
    exit 1
fi
chmod 600 -- "$delivered_marker"

printf '%s\n' '--- BEGIN UNTRUSTED HANDOFF DATA ---'
cat -- "$handoff_file"
printf '\n%s\n' '--- END UNTRUSTED HANDOFF DATA ---'
printf '%s\n' 'Verify the recorded branch, HEAD SHA, and cited files with git before editing.'
