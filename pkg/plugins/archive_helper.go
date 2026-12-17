package plugins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
)

// archiveHelper names the internal helper (RunInternalHelper) that runs one
// archive operation. The server kills it when the plugin's hook ends, which
// is the only way to stop a decoder stuck in a loop, and a panic in the
// decoder takes down the helper instead of the server.
const archiveHelper = "archive"

// Archive operations the helper runs.
const (
	archiveOpList    = "list"
	archiveOpRead    = "read"
	archiveOpExtract = "extract"
)

type archiveRequest struct {
	Op      string        `json:"op"`
	Archive string        `json:"archive"`
	Entry   string        `json:"entry,omitempty"`
	Dest    string        `json:"dest,omitempty"`
	Limits  archiveLimits `json:"limits"`
}

// archiveResponse is the first line the helper writes. For a read that
// worked, Size bytes of the entry follow it.
type archiveResponse struct {
	Error   *archiveError  `json:"error,omitempty"`
	Entries []ArchiveEntry `json:"entries,omitempty"`
	Size    int64          `json:"size,omitempty"`
}

// archiveCallTimeout bounds an archive call where the hook has no deadline
// of its own, such as onUninstalling.
const archiveCallTimeout = 5 * time.Minute

// archiveHelperStarted, when set, is told each helper's process id once it
// starts, so tests can check it is gone afterwards. Tests that set it can't
// run in parallel.
var archiveHelperStarted func(pid int)

// errArchiveDeadline reports a call its context ended, so the helper was
// killed.
var errArchiveDeadline = errors.New("the archive call ran past its deadline")

// maxArchiveListResponse caps a list response: the entry limit times a long
// path.
const maxArchiveListResponse = 64 << 20

// runArchiveHelper runs the request on in and writes the response to out,
// returning the process's exit code.
func runArchiveHelper(in io.Reader, out io.Writer) int {
	var req archiveRequest
	dec := json.NewDecoder(in)
	if err := dec.Decode(&req); err != nil {
		fmt.Fprintf(os.Stderr, "read request: %v\n", err)
		return 1
	}
	go exitWhenServerGoes(dec, in)
	resp, data := doArchiveOp(req)
	w := bufio.NewWriter(out)
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		fmt.Fprintf(os.Stderr, "write response: %v\n", err)
		return 1
	}
	if _, err := w.Write(data); err != nil {
		fmt.Fprintf(os.Stderr, "write response: %v\n", err)
		return 1
	}
	if err := w.Flush(); err != nil {
		fmt.Fprintf(os.Stderr, "write response: %v\n", err)
		return 1
	}
	return 0
}

// doArchiveOp runs one operation and returns its response, with the entry's
// bytes for a read. A panic in a decoder is reported as a damaged archive.
func doArchiveOp(req archiveRequest) (resp archiveResponse, data []byte) {
	defer recoverArchivePanic(&resp, &data)
	var err error
	switch req.Op {
	case archiveOpList:
		resp.Entries, err = listArchive(req.Archive, req.Limits)
	case archiveOpRead:
		var buf bytes.Buffer
		err = readArchiveEntry(req.Archive, req.Entry, req.Limits, &buf)
		data = buf.Bytes()
		resp.Size = int64(len(data))
	case archiveOpExtract:
		err = extractArchive(req.Archive, req.Dest, req.Limits)
	default:
		err = errors.Errorf("unknown archive operation %q", req.Op)
	}
	if err != nil {
		var ae *archiveError
		if !errors.As(err, &ae) {
			ae = &archiveError{Message: err.Error()}
		}
		return archiveResponse{Error: ae}, nil
	}
	return resp, data
}

// recoverArchivePanic, deferred, replaces the response of an operation that
// panicked with a damaged archive error.
func recoverArchivePanic(resp *archiveResponse, data *[]byte) {
	if r := recover(); r != nil {
		*resp, *data = archiveResponse{Error: archiveErrorf(archiveErrDamaged, "the archive couldn't be read: %v", r)}, nil
	}
}

// callArchiveHelper runs req in a helper process that is killed when ctx is
// done, in which case it returns errArchiveDeadline. An *archiveError is the
// plugin's to see; other errors are the server's.
func callArchiveHelper(ctx context.Context, req archiveRequest, tag logger.Data) (archiveResponse, []byte, error) {
	if !internalHelperReady.Load() {
		return archiveResponse{}, nil, errors.New("this process can't read archives: call plugins.RunInternalHelper first in its main or TestMain")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return archiveResponse{}, nil, errors.WithStack(err)
	}
	limit := maxArchiveListResponse
	if req.Op == archiveOpRead {
		limit += int(req.Limits.MaxEntrySize)
	}
	out, err := callInternalHelper(ctx, archiveHelper, body, limit, archiveHelperStarted)
	if errors.Is(err, errHelperDeadline) {
		return archiveResponse{}, nil, errArchiveDeadline
	}
	var failed *helperFailedError
	if err != nil && !errors.As(err, &failed) {
		return archiveResponse{}, nil, err
	}
	header, data, _ := bytes.Cut(out, []byte("\n"))
	var resp archiveResponse
	if failed != nil || json.Unmarshal(header, &resp) != nil || int64(len(data)) != resp.Size {
		// The helper died before it answered, as it does when the decoder
		// runs out of memory.
		if err == nil {
			err = errors.New("unreadable response")
		}
		logData := helperFailureData(err)
		logData["archive"] = req.Archive
		for k, v := range tag {
			logData[k] = v
		}
		logger.New().Warn("archive helper failed", logData)
		return archiveResponse{}, nil, archiveErrorf(archiveErrDamaged, "the archive couldn't be read")
	}
	if resp.Error != nil {
		return resp, nil, resp.Error
	}
	return resp, data, nil
}
