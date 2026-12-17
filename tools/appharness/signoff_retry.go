package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// A retry is a failed signoff, never a pass. The unit tests passed, as
// did all flows on earlier targets. Only a new, explicit signoff can
// finish the failed target and run any later target in full.
type signoffRetry struct {
	Commit  string
	Release release
	Target  string
	Failed  []string
}

func retryPath(dir, sha string) string {
	return filepath.Join(dir, sha+".retry")
}

func (r signoffRetry) save(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.WithStack(err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.WriteFile(retryPath(dir, r.Commit), data, 0o600))
}

func recordSignoffFailure(ctx context.Context, root, dir, sha string, rel release, target string, cause error) {
	var failed *failedFlows
	if !errors.As(cause, &failed) || ctx.Err() != nil {
		return
	}
	if after, err := cleanHead(ctx, root); err != nil || after != sha {
		return
	}
	record := signoffRetry{Commit: sha, Release: rel, Target: target, Failed: failed.files}
	if err := record.save(dir); err != nil {
		fmt.Fprintln(os.Stderr, "appharness: couldn't save the failures:", err)
		return
	}
	fmt.Fprintln(os.Stderr, "appharness: after investigating, retry with mise ios:signoff -- -retry-failed")
}

func loadRetry(dir, sha string, rel release) (signoffRetry, error) {
	var r signoffRetry
	data, err := os.ReadFile(retryPath(dir, sha)) //nolint:gosec // The harness's own cache.
	if err != nil || json.Unmarshal(data, &r) != nil || r.Commit != sha || r.Release != rel ||
		(r.Target != checkoutTarget && r.Target != releaseTarget) || len(r.Failed) == 0 {
		return signoffRetry{}, errors.New("no failed flows recorded for this commit and release; run mise ios:signoff in full")
	}
	return r, nil
}

// failedFlows wraps only a failure that the report explains completely.
// A cancelled run, a missing result or a server rejecting a request must
// never become a pass just by rerunning a subset of the suite.
type failedFlows struct {
	err   error
	files []string
}

func (f *failedFlows) Error() string { return f.err.Error() }
func (f *failedFlows) Unwrap() error { return f.err }

func signoffFailure(err error, dir string, selected []string, warmUp string) error {
	if stoppedBySignal(err) {
		return err
	}
	flows, readErr := readFlowReport(filepath.Join(dir, "maestro-report.xml"))
	if readErr != nil {
		return err
	}
	pending := make(map[string]bool, len(selected))
	for _, path := range selected {
		pending[filepath.Clean(path)] = true
	}
	var failed []string
	for _, flow := range flows {
		if warmUp != "" && sameFile(flow.file, warmUp) {
			warmUp = ""
			continue
		}
		path, pathErr := filepath.Abs(flow.file)
		if pathErr != nil || !pending[path] || flow.skipped {
			return err
		}
		delete(pending, path)
		switch {
		case flow.failed:
			failed = append(failed, filepath.Base(path))
		case flow.status != "SUCCESS":
			return err
		}
	}
	if len(pending) != 0 || len(failed) == 0 {
		return err
	}
	return &failedFlows{err: err, files: failed}
}

type signoffTarget struct {
	server string
	retry  []string
}

func (r signoffRetry) plan(targets []string) ([]signoffTarget, error) {
	var plan []signoffTarget
	for _, target := range targets {
		if r.Target != "" && target != r.Target {
			continue
		}
		plan = append(plan, signoffTarget{server: target, retry: r.Failed})
		r = signoffRetry{}
	}
	if len(plan) == 0 {
		return nil, errors.New("the failed target isn't in this signoff, run mise ios:signoff in full")
	}
	return plan, nil
}

const diagnosticsPrefix = "shisho-signoff-failure-"

// Keep the evidence needed to investigate an intermittent assertion before
// retrying. The copy of the library and the database can be much larger.
func keepSignoffDiagnostics(dir string) (string, error) {
	dest, err := os.MkdirTemp(filepath.Dir(dir), diagnosticsPrefix)
	if err != nil {
		return "", errors.WithStack(err)
	}
	for _, name := range []string{"server.log", "maestro-report.xml", "maestro", "maestro-again-report.xml", "maestro-again"} {
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(dest, name)); err != nil && !os.IsNotExist(err) {
			return dest, errors.WithStack(err)
		}
	}
	return dest, nil
}

// Give automatic diagnostics a week, as on CI. Only the harness's
// MkdirTemp names end in digits. Explicit -keep runs have another prefix.
func pruneSignoffDiagnostics(tmp string, now time.Time) {
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return
	}
	for _, entry := range entries {
		digits, ok := strings.CutPrefix(entry.Name(), diagnosticsPrefix)
		if !entry.IsDir() || !ok || digits == "" || strings.Trim(digits, "0123456789") != "" {
			continue
		}
		if info, err := entry.Info(); err == nil && now.Sub(info.ModTime()) > 7*24*time.Hour {
			_ = os.RemoveAll(filepath.Join(tmp, entry.Name()))
		}
	}
}
