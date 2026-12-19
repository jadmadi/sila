#!/bin/sh
set -eu

# Portable Arm C session-end hook.
# Reads approved Markdown handoff bytes verbatim from stdin into a mode 0600
# file inside a private per-run directory outside the repository checkout.
# Never sources, evaluates, or interprets the handoff content.

if [ "$#" -ne 1 ]; then
    printf 'usage: %s <private-run-dir>\n' "$0" >&2
    exit 2
fi

run_dir="$1"

if [ -z "$run_dir" ] || [ ! -d "$run_dir" ] || [ -L "$run_dir" ]; then
    printf 'resume-end: private run directory missing or unsafe: %s\n' "$run_dir" >&2
    exit 1
fi

handoff_file="$run_dir/handoff.md"
tmp_file="$run_dir/.handoff.tmp.$$"

if [ -L "$handoff_file" ] || [ -L "$tmp_file" ]; then
    printf 'resume-end: refusing symlink target in %s\n' "$run_dir" >&2
    exit 1
fi

umask 077
(set -C; cat > "$tmp_file")

if [ ! -s "$tmp_file" ]; then
    rm -f -- "$tmp_file"
    printf 'resume-end: empty handoff input on stdin\n' >&2
    exit 1
fi

chmod 600 -- "$tmp_file"
mv -- "$tmp_file" "$handoff_file"
chmod 600 -- "$handoff_file"
