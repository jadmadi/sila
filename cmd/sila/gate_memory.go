package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/jadmadi/sila/internal/git"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/sentry"
)

// maxCommitMsgBytes bounds commit-msg buffer reads so `git commit -v` with a
// multi-megabyte diff below the scissors line cannot cause unbounded allocation.
const maxCommitMsgBytes = 1 << 20

func gateMemoryWriteSkipped() bool {
	return os.Getenv("SILA_SKIP_GATE") == "1" || os.Getenv("SILA_NO_GATE") == "1" || os.Getenv("SKIP_GATE") == "1"
}

func gitStagedFiles(cwd string) []string {
	out, err := exec.Command("git", "-C", cwd, "diff", "--cached", "--name-only").Output()
	if err != nil {
		return nil
	}
	return strings.Fields(string(out))
}

func readBoundedCommitMsg(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read commit message file %s: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCommitMsgBytes))
	if err != nil {
		return "", fmt.Errorf("read commit message file %s: %w", path, err)
	}
	return string(data), nil
}

// gateMemoryWritePreCommit runs during `pre-commit` before Git writes the new
// commit message. It reads only SILA_COMMIT_MSG (never `.git/COMMIT_EDITMSG`
// and never `git log -1`) and delegates subjectless runs in PreCommitMode so
// staged closure artifacts are enforced immediately without false-blocking docs
// commits.
func gateMemoryWritePreCommit(cwd string) gateCheck {
	subject := strings.TrimSpace(os.Getenv("SILA_COMMIT_MSG"))
	staged := gitStagedFiles(cwd)
	res := sentry.CheckMemoryWrite(sentry.MemoryWriteOptions{
		RepoRoot:      cwd,
		Subject:       subject,
		Staged:        staged,
		SessionID:     gateSessionID(cwd),
		PreCommitMode: subject == "",
	})
	return gateCheck{Name: res.Name, Status: res.Status, Detail: res.Detail}
}

func evalGateMemoryWriteSentry(cwd string) sentry.CommitMemoryWriteResult {
	subject := strings.TrimSpace(os.Getenv("SILA_COMMIT_MSG"))
	staged := gitStagedFiles(cwd)
	preCommitMode := false
	if subject == "" {
		if len(staged) == 0 {
			if out, err := exec.Command("git", "-C", cwd, "log", "-1", "--format=%B").Output(); err == nil {
				subject = sentry.CleanCommitMessage(string(out))
			}
		} else {
			preCommitMode = true
		}
	}
	return sentry.CheckMemoryWrite(sentry.MemoryWriteOptions{
		RepoRoot:      cwd,
		Subject:       subject,
		Staged:        staged,
		SessionID:     gateSessionID(cwd),
		PreCommitMode: preCommitMode,
	})
}

// gateMemoryWriteSentry runs during standalone `sila gate` (full tier). It
// never reads `.git/COMMIT_EDITMSG`, falls back to `git log -1 --format=%B`
// only when no files are staged, and uses PreCommitMode when staged files are
// present without an explicit SILA_COMMIT_MSG.
func gateMemoryWriteSentry(cwd string) gateCheck {
	res := evalGateMemoryWriteSentry(cwd)
	return gateCheck{Name: res.Name, Status: res.Status, Detail: res.Detail}
}

// gateMemoryWriteCommitMsg validates the exact candidate commit message file
// passed by Git's `commit-msg` hook (or SILA_COMMIT_MSG when msgFile is empty)
// against staged files (honoring GIT_INDEX_FILE from the environment).
func gateMemoryWriteCommitMsg(cwd, msgFile string) (sentry.CommitMemoryWriteResult, error) {
	if gateMemoryWriteSkipped() {
		return sentry.CommitMemoryWriteResult{
			Name:   "memory-write",
			Status: "skip",
			Detail: "skipped via SILA_SKIP_GATE",
		}, nil
	}
	if strings.TrimSpace(cwd) == "" {
		cwd, _ = os.Getwd()
	}
	var rawSubject string
	if strings.TrimSpace(msgFile) != "" {
		body, err := readBoundedCommitMsg(msgFile)
		if err != nil {
			return sentry.CommitMemoryWriteResult{}, err
		}
		rawSubject = body
	} else {
		rawSubject = os.Getenv("SILA_COMMIT_MSG")
	}
	staged := gitStagedFiles(cwd)
	res := sentry.CheckMemoryWrite(sentry.MemoryWriteOptions{
		RepoRoot:      cwd,
		Subject:       rawSubject,
		Staged:        staged,
		SessionID:     gateSessionID(cwd),
		PreCommitMode: false,
	})
	return res, nil
}

// runGateMemoryWriteStandalone executes `sila gate memory-write`.
func runGateMemoryWriteStandalone(ui render.UI, jsonOut, toonOut bool, args []string) {
	var msgFile, cwd string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			jsonOut = true
		case arg == "--toon":
			toonOut = true
		case strings.HasPrefix(arg, "--commit-msg-file="):
			msgFile = strings.TrimPrefix(arg, "--commit-msg-file=")
		case arg == "--commit-msg-file" && i+1 < len(args):
			msgFile = args[i+1]
			i++
		case strings.HasPrefix(arg, "--cwd="):
			cwd = strings.TrimPrefix(arg, "--cwd=")
		case arg == "--cwd" && i+1 < len(args):
			cwd = args[i+1]
			i++
		case !strings.HasPrefix(arg, "-") && msgFile == "":
			msgFile = arg
		}
	}
	if strings.TrimSpace(cwd) == "" {
		cwd, _ = os.Getwd()
	}

	var (
		res sentry.CommitMemoryWriteResult
		err error
	)
	if strings.TrimSpace(msgFile) != "" || strings.TrimSpace(os.Getenv("SILA_COMMIT_MSG")) != "" {
		res, err = gateMemoryWriteCommitMsg(cwd, msgFile)
	} else {
		res = evalGateMemoryWriteSentry(cwd)
	}
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"name": "memory-write", "status": "fail", "error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila gate memory-write: %v\n", err)
		}
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(res)
	} else if toonOut {
		check := gateCheck{Name: res.Name, Status: res.Status, Detail: res.Detail}
		fmt.Fprint(os.Stdout, renderGateTOON([]gateCheck{check}, res.Status != "fail"))
	} else {
		icon := ui.Dim("·")
		switch res.Status {
		case "pass":
			icon = ui.Green("✔")
		case "fail":
			icon = ui.Red("✖")
		}
		fmt.Fprintf(os.Stdout, "%s memory-write: %s\n", icon, res.Detail)
	}
	if res.Status == "fail" {
		os.Exit(1)
	}
}

// runHookCommitMsg executes `sila hook commit-msg <msg-file>` for Git's
// managed `commit-msg` hook. It exits 0 silently on pass/skip and prints an
// actionable failure message to stderr (or JSON when jsonOut) with exit 1 on fail.
func runHookCommitMsg(ui render.UI, cwd string, jsonOut bool, args []string) {
	var msgFile string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			jsonOut = true
		case strings.HasPrefix(arg, "--commit-msg-file="):
			msgFile = strings.TrimPrefix(arg, "--commit-msg-file=")
		case arg == "--commit-msg-file" && i+1 < len(args):
			msgFile = args[i+1]
			i++
		case !strings.HasPrefix(arg, "-") && msgFile == "":
			msgFile = arg
		}
	}
	res, err := gateMemoryWriteCommitMsg(cwd, msgFile)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"name": "memory-write", "status": "fail", "error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "✖ [sila] memory-write check failed: %v\n", err)
		}
		os.Exit(1)
	}
	if res.Status == "fail" {
		if jsonOut {
			emitJSON(res)
		} else {
			fmt.Fprintf(os.Stderr, "✖ [sila] memory-write check failed: %s\n", res.Detail)
		}
		os.Exit(1)
	}
	if jsonOut {
		emitJSON(res)
	}
}

// runHookInstallGitHooks installs sila's managed pre-commit and commit-msg git
// hooks for the sila source repository without overwriting foreign hooks.
func runHookInstallGitHooks(ui render.UI, cwd string, jsonOut bool) {
	mgr, err := git.NewManager(cwd)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila hook install: %v\n", err)
		}
		os.Exit(1)
	}
	h, err := mgr.InstallPreCommitHook()
	if errors.Is(err, git.ErrForeignHook) {
		msg := "existing pre-commit hook is not sila-managed; left untouched"
		if jsonOut {
			emitJSON(map[string]any{"error": msg, "status": "refused"})
		} else {
			fmt.Fprintf(os.Stderr, "sila hook install: %s\n", msg)
		}
		os.Exit(1)
	}
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila hook install: %v\n", err)
		}
		os.Exit(1)
	}
	installed := []string{h}
	var notes []string
	if cmh, cmErr := mgr.InstallCommitMsgHook(); cmErr == nil {
		installed = append(installed, cmh)
	} else if errors.Is(cmErr, git.ErrForeignHook) {
		notes = append(notes, "existing commit-msg hook is not sila-managed; left untouched")
	} else {
		if jsonOut {
			emitJSON(map[string]any{"error": cmErr.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila hook install: %v\n", cmErr)
		}
		os.Exit(1)
	}
	if jsonOut {
		payload := map[string]any{"installed": installed, "status": "installed"}
		if len(notes) > 0 {
			payload["notes"] = notes
		}
		emitJSON(payload)
		return
	}
	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · hook install")))
	for _, p := range installed {
		fmt.Fprintf(os.Stdout, "  %s installed hook: %s\n", ui.Green("✔"), ui.Dim(p))
	}
	for _, n := range notes {
		fmt.Fprintf(os.Stdout, "  %s %s\n", ui.Dim("•"), ui.Dim(n))
	}
}

func installGateCommitMsgHook(mgr *git.Manager, notes, errs []string) (string, []string, []string) {
	hookPath, cmErr := mgr.InstallCommitMsgHook()
	switch {
	case cmErr == nil:
		return hookPath, notes, errs
	case errors.Is(cmErr, git.ErrForeignHook):
		return "", append(notes, `a foreign commit-msg hook is in place; add 'sila hook commit-msg "$1"' to it`), errs
	default:
		return "", notes, append(errs, fmt.Sprintf("commit-msg hook: %v", cmErr))
	}
}
