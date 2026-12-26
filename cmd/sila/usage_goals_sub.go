package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/jadmadi/sila/internal/render"
)

// printSubcommandActionHelpFromTokens scans tokens after a subcommand, skipping
// known value-taking flags (such as -p <dir>, --project <dir>, --db <path>) and
// positional project operands until a recognized action verb is found.
func printSubcommandActionHelpFromTokens(sub string, tokens []string, ui render.UI, o io.Writer) bool {
	valueFlag := func(flagName string) bool {
		switch flagName {
		case "-p", "--p", "-project", "--project", "-db", "--db", "-agent", "--agent",
			"-reviewer", "--reviewer", "-files", "--files", "-touch", "--touch",
			"-title", "--title", "-desc", "--desc", "-description", "--description",
			"-depends-on", "--depends-on", "-deps", "--deps", "-seq", "--seq",
			"-sequence", "--sequence", "-shape", "--shape", "-status", "--status",
			"-commit", "--commit", "-evidence", "--evidence", "-reason", "--reason",
			"-note", "--note", "-session", "--session", "-format", "--format":
			return true
		default:
			return false
		}
	}
	for i := 0; i < len(tokens); i++ {
		tok := strings.TrimSpace(tokens[i])
		if tok == "" || tok == "--" {
			continue
		}
		if strings.HasPrefix(tok, "-") {
			if !strings.Contains(tok, "=") && valueFlag(tok) && i+1 < len(tokens) {
				i++
			}
			continue
		}
		if subcommandActionUsageTo(sub, tok, ui, o) {
			return true
		}
	}
	return false
}

// isDryRunPreviewInvocation reports whether argv invokes `sila goals create --dry-run`.
func isDryRunPreviewInvocation(sub string, rest []string) bool {
	s := strings.ToLower(strings.TrimSpace(sub))
	if s != "goals" && s != "goal" {
		return false
	}
	hasCreate, hasDryRun := false, false
	for _, tok := range rest {
		t := strings.ToLower(strings.TrimSpace(tok))
		if t == "create" || t == "new" || t == "add" {
			hasCreate = true
		}
		if t == "--dry-run" || t == "-dry-run" || t == "--dry-run=true" || t == "-dry-run=true" {
			hasDryRun = true
		}
	}
	return hasCreate && hasDryRun
}

// subcommandActionUsageTo prints command-specific help for nested subcommand
// verbs (such as `sila goals create --help` or `sila goals certify --help`).
// Returns true when dedicated help was written.
func subcommandActionUsageTo(sub, action string, ui render.UI, o io.Writer) bool {
	head := func(s string) { fmt.Fprintln(o, ui.Yellow(ui.Bold(s))) }
	line := func(flag, desc string) { fmt.Fprintf(o, "  %-28s %s\n", ui.Cyan(flag), desc) }

	switch strings.ToLower(strings.TrimSpace(sub)) {
	case "goals", "goal":
		switch strings.ToLower(strings.TrimSpace(action)) {
		case "create", "new", "add":
			fmt.Fprintln(o, ui.Cyan(ui.Bold("sila goals create"))+"  -  scaffold a goal package (goal.md, facts.md, plan.md) with validation and optional dry-run preview")
			fmt.Fprintln(o)
			head("Usage")
			fmt.Fprintln(o, "  sila goals create <slug> --files=\"<path,...>\" [options]")
			fmt.Fprintln(o, "  sila goals create <slug> --files=\"<path,...>\" --dry-run [--json]")
			fmt.Fprintln(o)
			head("Slug Format")
			fmt.Fprintln(o, "  Canonical slugs use lowercase letters, digits, and single hyphens (^[a-z0-9]+(?:-[a-z0-9]+)*$).")
			fmt.Fprintln(o, "  Non-conforming inputs (such as underscores or uppercase) are normalized and reported explicitly.")
			fmt.Fprintln(o)
			head("Required Options")
			line("--files=<path,...>", "Comma-separated target files or directories to touch (required; alias: --touch, --files-to-touch)")
			fmt.Fprintln(o)
			head("Options")
			line("--title=<text>", "Human-readable goal title (default: derived from slug)")
			line("--desc=<text>", "Goal description or summary (alias: --description)")
			line("--depends-on=<slugs>", "Comma-separated prerequisite goal slugs (alias: --deps)")
			line("--independent", "Explicitly mark goal as independent/disjoint")
			line("--seq=<N>", "Recommended sequence index for execution (alias: --sequence)")
			line("--tier=<tier>", "Classification: immediate, roadmap (default), nice-to-have, wont-fix")
			line("--shape=<ship|scout>", "Task shape: ship (code modification, default) or scout (non-mutating)")
			line("--invariants=<list>", "Semicolon-separated invariants for facts.md (alias: --invariant)")
			line("--tasks=<list>", "Semicolon-separated steps for plan.md (alias: --task)")
			line("--personas=<list>", "Comma-separated review personas/squad (aliases: --persona, --squad)")
			line("--status=<state>", "Goal status: pending (default) or implemented (retrospective)")
			line("--commit=<sha>", "Commit SHA for retrospective implemented goals (alias: --sha)")
			line("--work-package=<file>", "Path to structured work-package JSON contract")
			line("--spec-review=<file>", "Path to spec-review JSON contract (requires --work-package)")
			line("--template-dir=<path>", "Custom template directory for goal.md, facts.md, plan.md (alias: --template)")
			line("--no-template-scan", "Skip scanning existing goals for header conventions")
			line("--strict", "Reject creation if pre-flight warnings or file collisions exist")
			line("-f, --force", "Overwrite an existing goal package at goals/<slug>")
			line("-n, --dry-run", "Validate and preview planned files without writing to disk (alias: --preview)")
			line("--json", "Emit machine-readable JSON output (includes planned file contents under --dry-run)")
			line("-p, --project=<dir>", "Target repository directory")
			fmt.Fprintln(o)
			head("Examples")
			fmt.Fprintln(o, "  sila goals create auth-refresh --files=\"internal/auth/token.go\" --title=\"Auth Token Refresh\"")
			fmt.Fprintln(o, "  sila goals create auth-refresh --files=\"internal/auth/token.go\" --dry-run --json")
			return true

		case "certify":
			fmt.Fprintln(o, ui.Cyan(ui.Bold("sila goals certify"))+"  -  bind verification evidence to a goal and record certification.json")
			fmt.Fprintln(o)
			head("Usage")
			fmt.Fprintln(o, "  sila goals certify <slug> --evidence=<file> --reviewer=<name> [--note=\"...\"] [--json]")
			fmt.Fprintln(o, "  sila goals certify <slug> --evidence=<file> --self-certify --reason=\"<why>\" [--json]")
			fmt.Fprintln(o, "  sila goals certify <slug> --auto-run --reviewer=<name> [--note=\"...\"] [--json]")
			fmt.Fprintln(o)
			head("Reviewer Independence")
			fmt.Fprintln(o, "  Goals with a recorded producer (from claim.json or goal.md Isnad) cannot be certified")
			fmt.Fprintln(o, "  by the same agent or with an omitted/generic identity. Supply an independent --reviewer=<name>,")
			fmt.Fprintln(o, "  or opt into auditable solo certification with --self-certify --reason=\"<why>\".")
			fmt.Fprintln(o)
			head("Options")
			line("--evidence=<file>", "Markdown evidence (with standalone Verdict: PASS) or legacy JSON facts report")
			line("--auto-run", "Execute the goal's bound verification contract and certify on pass")
			line("--reviewer=<name>", "Independent reviewer identity recorded in certified_by")
			line("--agent=<name>", "Certifying agent identity (checked against producer independence)")
			line("--self-certify", "Explicitly allow local self-certification (records self_certified: true; requires --reason)")
			line("--reason=<text>", "Reason for --self-certify or --no-memory waiver")
			line("--note=<text>", "Optional certification note")
			line("--allow-uncommitted", "Stage certification with commit_sha=\"pending\" before closing commit")
			line("--no-memory", "Waive required memory-protocol verification (requires --reason)")
			line("--waiver=<text>", "Waiver note for contract certification gating")
			line("--session=<id>", "Reviewer session id (rejects same-session alias spoofing)")
			line("--json", "Emit machine-readable JSON output")
			line("-p, --project=<dir>", "Target repository directory")
			return true
		}
	}
	return false
}
