package plugins

import (
	"context"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/htmlutil"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
)

var errJSPanic = errors.New("JS runtime panicked")

// safeCallJS invokes a goja function with panic recovery. The goja runtime can
// panic on certain JS exceptions (e.g., nil pointer in handleThrow). This wrapper
// ensures plugin errors never crash the server.
//
// Note on cancellation: when the hook runner calls rt.vm.Interrupt() (see
// invokeHook), goja surfaces a *goja.InterruptedError as a normal return
// value from fn — it does not panic. That typed error flows through unwrapped
// so callers can detect it with errors.As. The recover() here is only for
// truly-unexpected runtime panics, which are still wrapped as errJSPanic.
func safeCallJS(fn goja.Callable, this goja.Value, args ...goja.Value) (result goja.Value, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = recoveredError(r)
		}
	}()
	result, err = fn(this, args...)
	return result, ownError(err)
}

// recoveredError turns a value recovered from a panic in plugin code into an
// error. An *InterruptedError stays as it is, so the caller can still tell
// cancellation from a real JS panic.
func recoveredError(r any) error {
	switch v := r.(type) {
	case *goja.InterruptedError:
		return v
	case *goja.Exception:
		return ownError(v)
	default:
		return errors.Wrapf(errJSPanic, "%v", r)
	}
}

// ownError returns err with the message of any JS exception in it read now.
// Reading it runs the thrown value's toString, which is plugin code, so it
// has to happen while the hook still holds the runtime and is watched.
func ownError(err error) (out error) {
	var exc *goja.Exception
	if !errors.As(err, &exc) {
		return err
	}
	defer func() {
		if r := recover(); r != nil {
			if ie, ok := r.(*goja.InterruptedError); ok {
				out = ie
				return
			}
			out = errors.New("the plugin threw a value whose message can't be read")
		}
	}()
	return errors.New(err.Error())
}

// invokeHook runs fn while watching ctx for cancellation. If ctx becomes Done
// before fn returns, the goja VM is interrupted, causing any in-flight JS to
// throw *goja.InterruptedError at the next safepoint. The hook ctx is also
// stored on the runtime so blocking host APIs (sleep, http, ffmpeg, shell)
// can thread cancellation into their native Go calls — vm.Interrupt only
// fires between JS statements, not inside time.Sleep / http.Client.Do / etc.
//
// Callers must already hold rt.mu (the exclusive hook lock), taken with
// rt.lockForHook so the call's shisho.log lines reach a HookLog. invokeHook
// guarantees rt.vm.ClearInterrupt() runs before it returns, so the next hook
// invocation on the same runtime starts with a clean interrupt flag even if
// this one was cancelled.
func invokeHook(ctx context.Context, rt *Runtime, fn func()) {
	rt.hookCtx = ctx
	done := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			rt.vm.Interrupt(ctx.Err())
		case <-done:
		}
	}()
	defer func() {
		close(done)
		// Wait for the watcher so a racing Interrupt() cannot land after we
		// ClearInterrupt() and poison the next hook on this runtime.
		<-watcherDone
		rt.vm.ClearInterrupt()
		rt.hookCtx = nil
	}()
	fn()
}

// ConvertResult is the result of an input converter hook.
type ConvertResult struct {
	Success    bool
	TargetPath string
	// NothingToDo says the source needs no converting. Success, TargetPath,
	// and Reason are then ignored.
	NothingToDo bool
	// Reason is why the converter declined, when it said, for the user.
	Reason string
}

// InputConverterTimeout is how long an input converter's convert() may run.
const InputConverterTimeout = 5 * time.Minute

// maxConvertReasonLength is the most characters of a converter's decline
// reason that are kept.
const maxConvertReasonLength = 1000

// ErrConverterTimedOut is returned by RunInputConverter when the converter
// ran past its time limit, rather than being stopped by its caller.
var ErrConverterTimedOut = errors.New("inputConverter.convert timed out")

// RunInputConverter invokes a plugin's inputConverter.convert() hook.
func (m *Manager) RunInputConverter(ctx context.Context, rt *Runtime, sourcePath, targetDir string) (*ConvertResult, error) {
	if rt.inputConverter == nil {
		return nil, errors.New("plugin does not have an inputConverter hook")
	}

	// The converter's time starts once it has the runtime, so waiting
	// behind another hook on the same plugin is never taken for a timeout.
	defer rt.lockForHook(ctx)()
	if err := ctx.Err(); err != nil {
		return nil, errors.WithStack(err)
	}

	parent := ctx
	timeout := m.inputConverterTimeout
	if timeout == 0 {
		timeout = InputConverterTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()

	// Set up FSContext
	pluginDir := filepath.Join(m.pluginDir, rt.scope, rt.pluginID)
	fsCtx := NewFSContext(pluginDir, rt.dataDir, []string{sourcePath, targetDir}, rt.manifest.Capabilities.FileAccess)
	rt.SetFSContext(fsCtx)
	defer func() {
		rt.SetFSContext(nil)
		fsCtx.Cleanup() //nolint:errcheck
	}()

	// Looking up convert and reading its result can run the plugin's
	// getters, so they run under the watcher too, and a panic from one is
	// returned as an error.
	var result *ConvertResult
	var callErr error
	invokeHook(ctx, rt, func() {
		defer func() {
			if r := recover(); r != nil {
				callErr = recoveredError(r)
			}
		}()
		result, callErr = callInputConverter(rt, sourcePath, targetDir, deadline)
	})
	if callErr != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && parent.Err() == nil {
			return nil, errors.Wrapf(ErrConverterTimedOut, "after %s", timeout)
		}
		return nil, callErr
	}
	return result, nil
}

// callInputConverter calls inputConverter.convert() and parses its result.
// It must run inside invokeHook.
func callInputConverter(rt *Runtime, sourcePath, targetDir string, deadline time.Time) (*ConvertResult, error) {
	converterObj := rt.inputConverter.ToObject(rt.vm)
	convertVal := converterObj.Get("convert")
	if convertVal == nil || goja.IsUndefined(convertVal) {
		return nil, errors.New("inputConverter.convert is not defined")
	}
	convertFn, ok := goja.AssertFunction(convertVal)
	if !ok {
		return nil, errors.New("inputConverter.convert is not a function")
	}

	contextObj := rt.vm.NewObject()
	contextObj.Set("sourcePath", sourcePath)         //nolint:errcheck
	contextObj.Set("targetDir", targetDir)           //nolint:errcheck
	contextObj.Set("deadline", deadline.UnixMilli()) //nolint:errcheck

	result, err := safeCallJS(convertFn, goja.Undefined(), rt.vm.ToValue(contextObj))
	if err != nil {
		return nil, errors.Wrap(err, "inputConverter.convert failed")
	}
	return parseConvertResult(rt.vm, result)
}

// RunFileParser invokes a plugin's fileParser.parse() hook.
func (m *Manager) RunFileParser(ctx context.Context, rt *Runtime, filePath, fileType string) (*mediafile.ParsedMetadata, error) {
	if rt.fileParser == nil {
		return nil, errors.New("plugin does not have a fileParser hook")
	}

	ctx, cancel := context.WithTimeout(ctx, 1*time.Minute)
	defer cancel()

	defer rt.lockForHook(ctx)()

	// Set up FSContext
	pluginDir := filepath.Join(m.pluginDir, rt.scope, rt.pluginID)
	fsCtx := NewFSContext(pluginDir, rt.dataDir, []string{filePath}, rt.manifest.Capabilities.FileAccess)
	rt.SetFSContext(fsCtx)
	defer func() {
		rt.SetFSContext(nil)
		fsCtx.Cleanup() //nolint:errcheck
	}()

	// Get the parse method
	parserObj := rt.fileParser.ToObject(rt.vm)
	parseVal := parserObj.Get("parse")
	if parseVal == nil || goja.IsUndefined(parseVal) {
		return nil, errors.New("fileParser.parse is not defined")
	}
	parseFn, ok := goja.AssertFunction(parseVal)
	if !ok {
		return nil, errors.New("fileParser.parse is not a function")
	}

	// Build the context argument
	contextObj := rt.vm.NewObject()
	contextObj.Set("filePath", filePath) //nolint:errcheck
	contextObj.Set("fileType", fileType) //nolint:errcheck

	// Call the hook under a watcher that forwards ctx cancellation into the VM.
	var result goja.Value
	var callErr error
	invokeHook(ctx, rt, func() {
		result, callErr = safeCallJS(parseFn, goja.Undefined(), rt.vm.ToValue(contextObj))
	})
	if callErr != nil {
		return nil, errors.Wrap(callErr, "fileParser.parse failed")
	}

	// Parse the result
	md, err := parseParsedMetadata(rt.vm, result)
	if err != nil {
		return nil, err
	}

	// Default DataSource to this plugin's identity if not set by the plugin
	if md.DataSource == "" {
		md.DataSource = models.PluginDataSource(rt.scope, rt.pluginID)
	}

	return md, nil
}

// SearchResponse is the result of a metadata enricher's search() hook.
// Results are ParsedMetadata directly — no intermediate SearchResult type.
type SearchResponse struct {
	Results []mediafile.ParsedMetadata
}

// EnricherFileContext returns the `file` hint of a metadata enricher's
// search context for f, and the paths the enricher may read: every Track of
// an audiobook File in play order, or else the File's own path. filePath is
// the File's own path, which for an audiobook is its first Track's, and
// duration is the whole File's (ADR 0035). Only audiobook Files have
// trackPaths; one whose Tracks aren't loaded is a File of one Track.
func EnricherFileContext(f *models.File) (map[string]interface{}, []string) {
	fileCtx := map[string]interface{}{
		"fileType":      f.FileType,
		"filePath":      f.Filepath,
		"filesizeBytes": f.FilesizeBytes,
	}
	if f.AudiobookDurationSeconds != nil {
		fileCtx["duration"] = *f.AudiobookDurationSeconds
	}
	if f.PageCount != nil {
		fileCtx["pageCount"] = *f.PageCount
	}
	if !models.IsAudiobookFileType(f.FileType) {
		return fileCtx, []string{f.Filepath}
	}
	trackPaths := []string{f.Filepath}
	if len(f.Tracks) > 0 {
		tracks := slices.Clone(f.Tracks)
		models.SortTracks(tracks)
		trackPaths = models.TrackPaths(tracks)
	}
	// The plugin gets its own copy: one it could change must never decide
	// what a later enricher may read.
	fileCtx["trackPaths"] = slices.Clone(trackPaths)
	return fileCtx, trackPaths
}

// RunMetadataSearch invokes a plugin's metadataEnricher.search() hook.
//
// readablePaths grants the enricher read-only access to exactly those files
// (the enrichment target's, from EnricherFileContext) via FSContext's
// read-only allowedPaths; empty paths grant nothing. Without them, enrichers
// get no filesystem access beyond the plugin's own directory unless they
// declare the broader fileAccess capability. Writes to the target paths are
// NOT granted; a plugin that needs to modify files must declare
// fileAccess: readwrite explicitly.
func (m *Manager) RunMetadataSearch(ctx context.Context, rt *Runtime, searchCtx map[string]interface{}, readablePaths ...string) (*SearchResponse, error) {
	if rt.metadataEnricher == nil {
		return nil, errors.New("plugin does not have a metadataEnricher hook")
	}

	ctx, cancel := context.WithTimeout(ctx, 1*time.Minute)
	defer cancel()

	defer rt.lockForHook(ctx)()

	// Scope FS access to the target's files only, read-only. Using the
	// read-only allowedPaths list means a malicious enricher cannot overwrite
	// the user's book file: isWriteAllowed does not consult this list. An
	// empty path is dropped, since it would resolve to the working directory.
	pluginDir := filepath.Join(m.pluginDir, rt.scope, rt.pluginID)
	fsCtx := NewFSContext(pluginDir, rt.dataDir, nil, rt.manifest.Capabilities.FileAccess)
	if allowed := slices.DeleteFunc(slices.Clone(readablePaths), func(p string) bool { return p == "" }); len(allowed) > 0 {
		fsCtx.SetReadOnlyAllowedPaths(allowed)
	}
	rt.SetFSContext(fsCtx)
	defer func() {
		rt.SetFSContext(nil)
		fsCtx.Cleanup() //nolint:errcheck
	}()

	// Get the search method
	enricherObj := rt.metadataEnricher.ToObject(rt.vm)
	searchVal := enricherObj.Get("search")
	if searchVal == nil || goja.IsUndefined(searchVal) {
		return nil, errors.New("metadataEnricher.search is not defined")
	}
	searchFn, ok := goja.AssertFunction(searchVal)
	if !ok {
		return nil, errors.New("metadataEnricher.search is not a function")
	}

	// Call the hook under a watcher that forwards ctx cancellation into the VM.
	var result goja.Value
	var callErr error
	invokeHook(ctx, rt, func() {
		result, callErr = safeCallJS(searchFn, goja.Undefined(), rt.vm.ToValue(searchCtx))
	})
	if callErr != nil {
		return nil, errors.Wrap(callErr, "metadataEnricher.search failed")
	}

	// Parse the result
	return parseSearchResponse(rt.vm, result, rt.scope, rt.pluginID), nil
}

// parseConvertResult maps a JS result object to ConvertResult.
func parseConvertResult(vm *goja.Runtime, val goja.Value) (*ConvertResult, error) {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return nil, errors.New("inputConverter.convert returned nil/undefined")
	}

	obj := val.ToObject(vm)
	result := &ConvertResult{}

	successVal := obj.Get("success")
	if successVal != nil && !goja.IsUndefined(successVal) {
		result.Success = successVal.ToBoolean()
	}

	nothingVal := obj.Get("nothingToDo")
	if nothingVal != nil && !goja.IsUndefined(nothingVal) {
		result.NothingToDo = nothingVal.ToBoolean()
	}

	targetPathVal := obj.Get("targetPath")
	if targetPathVal != nil && !goja.IsUndefined(targetPathVal) && !goja.IsNull(targetPathVal) {
		result.TargetPath = targetPathVal.String()
	}

	reasonVal := obj.Get("reason")
	if reasonVal != nil && !goja.IsUndefined(reasonVal) && !goja.IsNull(reasonVal) {
		reason := []rune(strings.TrimSpace(reasonVal.String()))
		if len(reason) > maxConvertReasonLength {
			reason = append(reason[:maxConvertReasonLength-1], '…')
		}
		result.Reason = string(reason)
	}

	return result, nil
}

// parseSearchResponse maps a JS search result to SearchResponse.
// Each result is parsed directly into ParsedMetadata. The releaseDate field
// is parsed from "2006-01-02" or RFC3339 format strings into *time.Time.
// PluginScope and PluginID are set on each result for server-side tracking.
func parseSearchResponse(vm *goja.Runtime, val goja.Value, pluginScope, pluginID string) *SearchResponse {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return &SearchResponse{}
	}

	obj := val.ToObject(vm)
	resultsVal := obj.Get("results")
	if resultsVal == nil || goja.IsUndefined(resultsVal) || goja.IsNull(resultsVal) {
		return &SearchResponse{}
	}

	resultsObj := resultsVal.ToObject(vm)
	lengthVal := resultsObj.Get("length")
	if lengthVal == nil || goja.IsUndefined(lengthVal) {
		return &SearchResponse{}
	}
	length := int(lengthVal.ToInteger())

	results := make([]mediafile.ParsedMetadata, 0, length)
	for i := 0; i < length; i++ {
		itemVal := resultsObj.Get(intToString(i))
		if itemVal == nil || goja.IsUndefined(itemVal) || goja.IsNull(itemVal) {
			continue
		}
		itemObj := itemVal.ToObject(vm)

		md := mediafile.ParsedMetadata{
			Title:       getStringField(itemObj, "title"),
			Description: htmlutil.StripTags(getStringField(itemObj, "description")),
			Publisher:   getStringField(itemObj, "publisher"),
			Subtitle:    getStringField(itemObj, "subtitle"),
			Series:      getStringField(itemObj, "series"),
			URL:         getStringField(itemObj, "url"),
			CoverURL:    getStringField(itemObj, "coverUrl"),
			PluginScope: pluginScope,
			PluginID:    pluginID,
		}

		// releaseDate -> *time.Time (parse inline)
		releaseDateStr := getStringField(itemObj, "releaseDate")
		if releaseDateStr != "" {
			t, err := time.Parse("2006-01-02", releaseDateStr)
			if err != nil {
				t, err = time.Parse(time.RFC3339, releaseDateStr)
			}
			if err == nil {
				md.ReleaseDate = &t
			}
		}

		md.SeriesNumber, md.SeriesNumberEnd, md.SeriesNumberUnit = parsePluginSeriesNumberGroup(itemObj)

		// confidence -> *float64 (only accept 0-1; results are ranked by
		// confidence across plugins, so NaN or an out-of-range score would
		// break or dominate the ranking)
		confidenceVal := itemObj.Get("confidence")
		if confidenceVal != nil && !goja.IsUndefined(confidenceVal) && !goja.IsNull(confidenceVal) {
			c := confidenceVal.ToFloat()
			if c >= 0 && c <= 1 {
				md.Confidence = &c
			}
		}

		// coverPage -> *int (only accept finite non-negative integers; reject
		// negative, NaN, and Infinity to avoid broken previews downstream)
		coverPageVal := itemObj.Get("coverPage")
		if coverPageVal != nil && !goja.IsUndefined(coverPageVal) && !goja.IsNull(coverPageVal) {
			f := coverPageVal.ToFloat()
			if !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 {
				cp := int(f)
				md.CoverPage = &cp
			}
		}

		// genres -> []string
		genresVal := itemObj.Get("genres")
		if genresVal != nil && !goja.IsUndefined(genresVal) && !goja.IsNull(genresVal) {
			md.Genres = parseStringArray(vm, genresVal)
		}

		// tags -> []string
		tagsVal := itemObj.Get("tags")
		if tagsVal != nil && !goja.IsUndefined(tagsVal) && !goja.IsNull(tagsVal) {
			md.Tags = parseStringArray(vm, tagsVal)
		}

		// narrators -> []string
		narratorsVal := itemObj.Get("narrators")
		if narratorsVal != nil && !goja.IsUndefined(narratorsVal) && !goja.IsNull(narratorsVal) {
			md.Narrators = parseStringArray(vm, narratorsVal)
		}

		// authors -> []ParsedAuthor
		authorsVal := itemObj.Get("authors")
		if authorsVal != nil && !goja.IsUndefined(authorsVal) && !goja.IsNull(authorsVal) {
			md.Authors = parseAuthors(vm, authorsVal)
		}

		// identifiers -> []ParsedIdentifier
		identifiersVal := itemObj.Get("identifiers")
		if identifiersVal != nil && !goja.IsUndefined(identifiersVal) && !goja.IsNull(identifiersVal) {
			md.Identifiers = parseIdentifiers(vm, identifiersVal)
		}

		// language -> *string (BCP 47 tag, normalized)
		languageStr := getStringField(itemObj, "language")
		if languageStr != "" {
			md.Language = mediafile.NormalizeLanguage(languageStr)
		}

		// abridged -> *bool
		abridgedVal := itemObj.Get("abridged")
		if abridgedVal != nil && !goja.IsUndefined(abridgedVal) && !goja.IsNull(abridgedVal) {
			b := abridgedVal.ToBoolean()
			md.Abridged = &b
		}

		results = append(results, md)
	}

	return &SearchResponse{Results: results}
}

// parseParsedMetadata maps a JS metadata object to mediafile.ParsedMetadata.
func parseParsedMetadata(vm *goja.Runtime, val goja.Value) (*mediafile.ParsedMetadata, error) {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return nil, errors.New("metadata result is nil/undefined")
	}

	obj := val.ToObject(vm)
	md := &mediafile.ParsedMetadata{}

	// String fields
	md.Title = getStringField(obj, "title")
	md.Subtitle = getStringField(obj, "subtitle")
	md.Series = getStringField(obj, "series")
	md.Description = htmlutil.StripTags(getStringField(obj, "description")) // strip HTML for clean display
	md.Publisher = getStringField(obj, "publisher")
	md.URL = getStringField(obj, "url")
	md.CoverMimeType = getStringField(obj, "coverMimeType")
	md.CoverURL = getStringField(obj, "coverUrl")
	md.DataSource = getStringField(obj, "dataSource")

	md.SeriesNumber, md.SeriesNumberEnd, md.SeriesNumberUnit = parsePluginSeriesNumberGroup(obj)

	// authors -> []ParsedAuthor
	authorsVal := obj.Get("authors")
	if authorsVal != nil && !goja.IsUndefined(authorsVal) && !goja.IsNull(authorsVal) {
		md.Authors = parseAuthors(vm, authorsVal)
	}

	// narrators -> []string
	narratorsVal := obj.Get("narrators")
	if narratorsVal != nil && !goja.IsUndefined(narratorsVal) && !goja.IsNull(narratorsVal) {
		md.Narrators = parseStringArray(vm, narratorsVal)
	}

	// genres -> []string
	genresVal := obj.Get("genres")
	if genresVal != nil && !goja.IsUndefined(genresVal) && !goja.IsNull(genresVal) {
		md.Genres = parseStringArray(vm, genresVal)
	}

	// tags -> []string
	tagsVal := obj.Get("tags")
	if tagsVal != nil && !goja.IsUndefined(tagsVal) && !goja.IsNull(tagsVal) {
		md.Tags = parseStringArray(vm, tagsVal)
	}

	// releaseDate -> *time.Time (tries "2006-01-02" and RFC3339 formats for
	// consistency with parseSearchResponse)
	releaseDateVal := obj.Get("releaseDate")
	if releaseDateVal != nil && !goja.IsUndefined(releaseDateVal) && !goja.IsNull(releaseDateVal) {
		dateStr := releaseDateVal.String()
		if dateStr != "" {
			t, err := time.Parse("2006-01-02", dateStr)
			if err != nil {
				t, err = time.Parse(time.RFC3339, dateStr)
			}
			if err == nil {
				md.ReleaseDate = &t
			}
		}
	}

	// coverData -> []byte (from ArrayBuffer)
	coverDataVal := obj.Get("coverData")
	if coverDataVal != nil && !goja.IsUndefined(coverDataVal) && !goja.IsNull(coverDataVal) {
		md.CoverData = parseByteData(coverDataVal)
	}

	// coverPage -> *int (only accept finite non-negative integers; reject
	// negative, NaN, and Infinity to avoid broken previews downstream)
	coverPageVal := obj.Get("coverPage")
	if coverPageVal != nil && !goja.IsUndefined(coverPageVal) && !goja.IsNull(coverPageVal) {
		f := coverPageVal.ToFloat()
		if !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 {
			cp := int(f)
			md.CoverPage = &cp
		}
	}

	// duration -> time.Duration (from seconds float)
	durationVal := obj.Get("duration")
	if durationVal != nil && !goja.IsUndefined(durationVal) && !goja.IsNull(durationVal) {
		seconds := durationVal.ToFloat()
		md.Duration = time.Duration(seconds * float64(time.Second))
	}

	// bitrateBps -> int
	bitrateVal := obj.Get("bitrateBps")
	if bitrateVal != nil && !goja.IsUndefined(bitrateVal) && !goja.IsNull(bitrateVal) {
		md.BitrateBps = int(bitrateVal.ToInteger())
	}

	// pageCount -> *int
	pageCountVal := obj.Get("pageCount")
	if pageCountVal != nil && !goja.IsUndefined(pageCountVal) && !goja.IsNull(pageCountVal) {
		pc := int(pageCountVal.ToInteger())
		md.PageCount = &pc
	}

	// identifiers -> []ParsedIdentifier
	identifiersVal := obj.Get("identifiers")
	if identifiersVal != nil && !goja.IsUndefined(identifiersVal) && !goja.IsNull(identifiersVal) {
		md.Identifiers = parseIdentifiers(vm, identifiersVal)
	}

	// chapters -> []ParsedChapter
	chaptersVal := obj.Get("chapters")
	if chaptersVal != nil && !goja.IsUndefined(chaptersVal) && !goja.IsNull(chaptersVal) {
		md.Chapters = parseChapters(vm, chaptersVal)
	}

	// language -> *string (BCP 47 tag, normalized)
	languageStr := getStringField(obj, "language")
	if languageStr != "" {
		md.Language = mediafile.NormalizeLanguage(languageStr)
	}

	// abridged -> *bool
	abridgedVal := obj.Get("abridged")
	if abridgedVal != nil && !goja.IsUndefined(abridgedVal) && !goja.IsNull(abridgedVal) {
		b := abridgedVal.ToBoolean()
		md.Abridged = &b
	}

	return md, nil
}

// getStringField reads a string property from a JS object, returning "" if absent/null/undefined.
func getStringField(obj *goja.Object, name string) string {
	val := obj.Get(name)
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return ""
	}
	return val.String()
}

// parseAuthors maps a JS array of {name, role} to []ParsedAuthor.
func parseAuthors(vm *goja.Runtime, val goja.Value) []mediafile.ParsedAuthor {
	obj := val.ToObject(vm)
	lengthVal := obj.Get("length")
	if lengthVal == nil || goja.IsUndefined(lengthVal) {
		return nil
	}
	length := int(lengthVal.ToInteger())

	authors := make([]mediafile.ParsedAuthor, 0, length)
	for i := 0; i < length; i++ {
		itemVal := obj.Get(intToString(i))
		if itemVal == nil || goja.IsUndefined(itemVal) || goja.IsNull(itemVal) {
			continue
		}
		itemObj := itemVal.ToObject(vm)
		authors = append(authors, mediafile.ParsedAuthor{
			Name: getStringField(itemObj, "name"),
			Role: getStringField(itemObj, "role"),
		})
	}
	return authors
}

// parseStringArray maps a JS array of strings to []string.
func parseStringArray(vm *goja.Runtime, val goja.Value) []string {
	obj := val.ToObject(vm)
	lengthVal := obj.Get("length")
	if lengthVal == nil || goja.IsUndefined(lengthVal) {
		return nil
	}
	length := int(lengthVal.ToInteger())

	result := make([]string, 0, length)
	for i := 0; i < length; i++ {
		itemVal := obj.Get(intToString(i))
		if itemVal == nil || goja.IsUndefined(itemVal) || goja.IsNull(itemVal) {
			continue
		}
		result = append(result, itemVal.String())
	}
	return result
}

// parseIdentifiers maps a JS array of {type, value} to []ParsedIdentifier.
func parseIdentifiers(vm *goja.Runtime, val goja.Value) []mediafile.ParsedIdentifier {
	obj := val.ToObject(vm)
	lengthVal := obj.Get("length")
	if lengthVal == nil || goja.IsUndefined(lengthVal) {
		return nil
	}
	length := int(lengthVal.ToInteger())

	identifiers := make([]mediafile.ParsedIdentifier, 0, length)
	for i := 0; i < length; i++ {
		itemVal := obj.Get(intToString(i))
		if itemVal == nil || goja.IsUndefined(itemVal) || goja.IsNull(itemVal) {
			continue
		}
		itemObj := itemVal.ToObject(vm)
		identifiers = append(identifiers, mediafile.ParsedIdentifier{
			Type:  getStringField(itemObj, "type"),
			Value: getStringField(itemObj, "value"),
		})
	}
	return identifiers
}

// parseChapters maps a JS array of chapter objects to []ParsedChapter.
func parseChapters(vm *goja.Runtime, val goja.Value) []mediafile.ParsedChapter {
	obj := val.ToObject(vm)
	lengthVal := obj.Get("length")
	if lengthVal == nil || goja.IsUndefined(lengthVal) {
		return nil
	}
	length := int(lengthVal.ToInteger())

	chapters := make([]mediafile.ParsedChapter, 0, length)
	for i := 0; i < length; i++ {
		itemVal := obj.Get(intToString(i))
		if itemVal == nil || goja.IsUndefined(itemVal) || goja.IsNull(itemVal) {
			continue
		}
		chapters = append(chapters, parseChapter(vm, itemVal))
	}
	return chapters
}

// parseChapter maps a single JS chapter object to ParsedChapter. It does not
// check the sign of startPage: chapter policy belongs to the scan
// (dropNegativeStartPageChapters in pkg/worker), so keep sign checks out of
// pkg/plugins and the SDK types.
func parseChapter(vm *goja.Runtime, val goja.Value) mediafile.ParsedChapter {
	obj := val.ToObject(vm)
	ch := mediafile.ParsedChapter{
		Title: getStringField(obj, "title"),
	}

	startPageVal := obj.Get("startPage")
	if startPageVal != nil && !goja.IsUndefined(startPageVal) && !goja.IsNull(startPageVal) {
		sp := int(startPageVal.ToInteger())
		ch.StartPage = &sp
	}

	startTimestampVal := obj.Get("startTimestampMs")
	if startTimestampVal != nil && !goja.IsUndefined(startTimestampVal) && !goja.IsNull(startTimestampVal) {
		ts := startTimestampVal.ToInteger()
		ch.StartTimestampMs = &ts
	}

	hrefVal := obj.Get("href")
	if hrefVal != nil && !goja.IsUndefined(hrefVal) && !goja.IsNull(hrefVal) {
		href := hrefVal.String()
		ch.Href = &href
	}

	childrenVal := obj.Get("children")
	if childrenVal != nil && !goja.IsUndefined(childrenVal) && !goja.IsNull(childrenVal) {
		ch.Children = parseChapters(vm, childrenVal)
	}

	return ch
}

// parseByteData extracts bytes from a JS ArrayBuffer value.
func parseByteData(val goja.Value) []byte {
	exported := val.Export()
	switch v := exported.(type) {
	case goja.ArrayBuffer:
		return v.Bytes()
	case []byte:
		return v
	default:
		return nil
	}
}

// intToString converts an int to its string representation for JS array indexing.
func intToString(i int) string {
	return strconv.Itoa(i)
}

// RunOnUninstalling invokes a plugin's optional onUninstalling() lifecycle hook.
// This is called before uninstall to give the plugin a chance to clean up.
// Errors in the hook do not prevent uninstall.
func (m *Manager) RunOnUninstalling(rt *Runtime) {
	if rt.onUninstalling == nil {
		return
	}

	rt.mu.Lock()
	defer rt.mu.Unlock()

	// Set up FSContext for the hook (plugin dir + data dir only)
	pluginDir := filepath.Join(m.pluginDir, rt.scope, rt.pluginID)
	fsCtx := NewFSContext(pluginDir, rt.dataDir, nil, rt.manifest.Capabilities.FileAccess)
	rt.SetFSContext(fsCtx)
	defer func() {
		rt.SetFSContext(nil)
		fsCtx.Cleanup() //nolint:errcheck
	}()

	// Call the hook — errors don't prevent uninstall
	log := logger.New()
	_, err := safeCallJS(rt.onUninstalling, goja.Undefined())
	if err != nil {
		log.Warn("onUninstalling hook failed", logger.Data{
			"plugin": rt.scope + "/" + rt.pluginID,
			"error":  err.Error(),
		})
	}
}
