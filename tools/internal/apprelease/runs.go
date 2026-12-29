package apprelease

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"

	"github.com/pkg/errors"
)

// BuildCommit is the commit a build came from: its number is the run number
// of the upload workflow. The store has the build, so the run uploaded it.
func (p Platform) BuildCommit(ctx context.Context, number string) (string, error) {
	run, err := p.findRun(ctx, number)
	return run.HeadSHA, err
}

// UploadedBuildCommit is BuildCommit for a number the store hasn't vouched
// for. A run that found no app change has a number too, but made no build.
// Only a run's first attempt uploads: the workflows refuse reruns.
func (p Platform) UploadedBuildCommit(ctx context.Context, number string) (string, error) {
	run, err := p.findRun(ctx, number)
	if err != nil {
		return "", err
	}
	//nolint:gosec // The run's id is what gh printed.
	view, err := exec.CommandContext(ctx, "gh", "run", "view", run.DatabaseID.String(), "--attempt", "1", "--json", "jobs").Output()
	if err != nil {
		return "", errors.Wrapf(err, "read %s run %s", p.Builds, number)
	}
	if ran, err := p.Uploaded(view); err != nil {
		return "", err
	} else if !ran {
		return "", errors.Errorf("%s run %s uploaded nothing, so there's no build %s", p.Builds, number, number)
	}
	return run.HeadSHA, nil
}

func (p Platform) findRun(ctx context.Context, number string) (WorkflowRun, error) {
	out, err := exec.CommandContext(ctx, "gh", "run", "list", "--workflow", p.Workflow, "--branch", "master", //nolint:gosec // The platform's own workflow.
		"--limit", "1000", "--json", "number,databaseId,headSha").Output()
	if err != nil {
		return WorkflowRun{}, errors.Wrapf(err, "list %s's runs", p.Workflow)
	}
	return p.RunOf(out, number)
}

// WorkflowRun is a run from `gh run list --json number,databaseId,headSha`.
type WorkflowRun struct {
	Number     json.Number `json:"number"`
	DatabaseID json.Number `json:"databaseId"`
	HeadSHA    string      `json:"headSha"`
}

// RunOf is the run numbered number in a `gh run list` listing.
func (p Platform) RunOf(listing []byte, number string) (WorkflowRun, error) {
	var runs []WorkflowRun
	if err := json.NewDecoder(bytes.NewReader(listing)).Decode(&runs); err != nil {
		return WorkflowRun{}, errors.WithStack(err)
	}
	for _, run := range runs {
		if run.Number.String() == number {
			return run, nil
		}
	}
	return WorkflowRun{}, errors.Errorf("no %s run %s, so its build's commit is unknown", p.Builds, number)
}

// Uploaded says whether a run's upload step succeeded, from `gh run view
// --json jobs`; a step after it can fail its job.
func (p Platform) Uploaded(view []byte) (bool, error) {
	type step struct {
		Name       string `json:"name"`
		Conclusion string `json:"conclusion"`
	}
	var run struct {
		Jobs []struct {
			step
			Steps []step `json:"steps"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(view, &run); err != nil {
		return false, errors.WithStack(err)
	}
	for _, job := range run.Jobs {
		if job.Name != p.UploadJob {
			continue
		}
		for _, s := range job.Steps {
			if s.Name == p.UploadStep {
				return s.Conclusion == "success", nil
			}
		}
	}
	return false, nil
}
