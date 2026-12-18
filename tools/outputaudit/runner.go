package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

type groupBatch struct {
	group string
	specs []SurfaceSpec
}

func auditWorkerLimit(n int) int {
	if n <= 1 {
		return 1
	}
	limit := runtime.NumCPU()
	if limit < 2 {
		limit = 2
	}
	if limit > 8 {
		limit = 8
	}
	if n < limit {
		return n
	}
	return limit
}

func executeGroupBatches(silaBin string, batches []groupBatch) ([]CaptureRecord, error) {
	if len(batches) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	perBatch := make([][]CaptureRecord, len(batches))
	jobs := make(chan int, len(batches))
	for i := range batches {
		jobs <- i
	}
	close(jobs)

	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)
	workers := auditWorkerLimit(len(batches))
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				recs, err := runGroupBatch(ctx, silaBin, batches[idx])
				if err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
				perBatch[idx] = recs
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	total := 0
	for _, recs := range perBatch {
		total += len(recs)
	}
	all := make([]CaptureRecord, 0, total)
	for _, recs := range perBatch {
		all = append(all, recs...)
	}
	return all, nil
}

func runGroupBatch(parentCtx context.Context, silaBin string, batch groupBatch) ([]CaptureRecord, error) {
	sb, err := mkSandbox(silaBin)
	if err != nil {
		return nil, err
	}
	defer sb.Close()
	env := sandboxEnv(sb)

	// Pure read-only help groups have dozens of independent --help invocations
	// that never mutate sandbox state and can safely execute concurrently.
	allReadOnlyHelp := len(batch.specs) > 1
	for _, s := range batch.specs {
		if s.Mode != "help" {
			allReadOnlyHelp = false
			break
		}
	}
	if allReadOnlyHelp {
		return runSpecsConcurrently(parentCtx, sb, env, batch.specs)
	}

	records := make([]CaptureRecord, 0, len(batch.specs))
	for _, spec := range batch.specs {
		if parentCtx.Err() != nil {
			return nil, parentCtx.Err()
		}
		rec, err := executeSurfaceSpec(parentCtx, sb, env, spec)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	return records, nil
}

func runSpecsConcurrently(parentCtx context.Context, sb *Sandbox, env []string, specs []SurfaceSpec) ([]CaptureRecord, error) {
	ctx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	records := make([]CaptureRecord, len(specs))
	jobs := make(chan int, len(specs))
	for i := range specs {
		jobs <- i
	}
	close(jobs)

	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)
	workers := auditWorkerLimit(len(specs))
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				rec, err := executeSurfaceSpec(ctx, sb, env, specs[idx])
				if err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
				records[idx] = rec
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return records, nil
}

func executeSurfaceSpec(parentCtx context.Context, sb *Sandbox, env []string, spec SurfaceSpec) (CaptureRecord, error) {
	ctx, cancel := context.WithTimeout(parentCtx, spec.Timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, sb.SilaBin, spec.Argv...)
	cmd.Dir = sb.RepoDir
	cmd.Env = env
	if spec.Stdin != "" {
		cmd.Stdin = strings.NewReader(spec.Stdin)
	}
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	runErr := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return CaptureRecord{}, fmt.Errorf("surface %q timed out after %s", spec.Label, spec.Timeout)
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return CaptureRecord{}, ctx.Err()
	}

	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			return CaptureRecord{}, fmt.Errorf("surface %q execution failed: %w", spec.Label, runErr)
		}
	}

	if exitCode != spec.ExpectedExit {
		return CaptureRecord{}, fmt.Errorf("surface %q exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s",
			spec.Label, exitCode, spec.ExpectedExit, stdoutBuf.String(), stderrBuf.String())
	}

	normOut := NormalizeOutput(stdoutBuf.String(), sb.Root, sb.HomeDir, sb.RepoDir)
	normErr := NormalizeOutput(stderrBuf.String(), sb.Root, sb.HomeDir, sb.RepoDir)
	if !spec.ExpectEmpty && normOut == "" && normErr == "" {
		return CaptureRecord{}, fmt.Errorf("surface %q produced unexpected empty stdout and stderr", spec.Label)
	}

	return CaptureRecord{
		Group:        spec.Group,
		Label:        spec.Label,
		Command:      spec.Command,
		Argv:         "sila " + strings.Join(spec.Argv, " "),
		Mode:         spec.Mode,
		ExpectedExit: spec.ExpectedExit,
		ExitCode:     exitCode,
		StdoutBytes:  len(normOut),
		StderrBytes:  len(normErr),
		GoldenFile:   spec.Golden,
		FullFile:     filepath.ToSlash(filepath.Join("full", spec.Label+".txt")),
		Stdout:       normOut,
		Stderr:       normErr,
	}, nil
}
