package worker

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/gabriel-vasile/mimetype"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
)

// maxChainedConversionRounds is how many times the files input converters
// produce go back through the converters in one pass, after the first round
// on the discovered files. It stops a pair of converters that feed each
// other from looping.
const maxChainedConversionRounds = 3

// conversionLog receives the conversion step's log lines: the scan's job
// log, or the monitor's logger.
type conversionLog struct {
	info func(msg string, data logger.Data)
	warn func(msg string, data logger.Data)
}

// inputConverter is one input converter plugin as a conversion pass sees it.
type inputConverter struct {
	rt  *plugins.Runtime
	cap *plugins.InputConverterCap
	key string
	// attempt is set only once a file the converters handle is found, as
	// it reads the plugin's settings.
	attempt     plugins.ConversionAttempt
	sourceTypes map[string]struct{}
	targetTypes map[string]struct{}
}

func (c *inputConverter) handles(ext string) bool {
	_, ok := c.sourceTypes[ext]
	return ok
}

// readsMIME reports whether c declares mimeType, or a type it's an alias or
// a kind of.
func (c *inputConverter) readsMIME(mimeType string) bool {
	mtype := mimetype.Lookup(mimeType)
	return mtype != nil && slices.ContainsFunc(c.cap.MIMETypes, mtype.Is)
}

// runOutcome is what came of offering a file to one input converter.
type runOutcome int

const (
	// runMade: it made output, a file of a type it declares in targetDir.
	runMade runOutcome = iota
	// runNoMIME: the file's MIME type couldn't be detected (err).
	runNoMIME
	// runWrongMIME: the plugin declares MIME types, and mimeType isn't one.
	runWrongMIME
	// runFailed: it failed (err), plugins.ErrConverterTimedOut when it ran
	// out of time.
	runFailed
	// runNothingToDo: the file needs no converting.
	runNothingToDo
	// runDeclined: it declined the file, with reason when it gave one.
	runDeclined
	// runStrayOutput: what it named (output) isn't a file in targetDir.
	runStrayOutput
	// runUndeclaredType: it made output, of a type it doesn't declare.
	runUndeclaredType
)

// converterRun is what one input converter made of a file, or why it made
// nothing.
type converterRun struct {
	outcome  runOutcome
	output   string
	mimeType string
	reason   string
	err      error
}

// runConverter offers the file at path to c, which writes what it makes in
// targetDir, and checks what it made: only a file in targetDir, never one it
// names elsewhere on the server, directly or through a link, and only of a
// type it declares. A Scan and an Upload both convert through it, so they
// take the same files from a converter.
func (w *Worker) runConverter(ctx context.Context, c *inputConverter, path, targetDir string) converterRun {
	if len(c.cap.MIMETypes) > 0 {
		mtype, err := mimetype.DetectFile(path)
		if err != nil {
			return converterRun{outcome: runNoMIME, err: err}
		}
		if !slices.ContainsFunc(c.cap.MIMETypes, mtype.Is) {
			return converterRun{outcome: runWrongMIME, mimeType: mtype.String()}
		}
	}
	result, err := w.pluginManager.RunInputConverter(ctx, c.rt, path, targetDir)
	if err != nil {
		return converterRun{outcome: runFailed, err: err}
	}
	if result.NothingToDo {
		return converterRun{outcome: runNothingToDo}
	}
	if !result.Success || result.TargetPath == "" {
		return converterRun{outcome: runDeclined, reason: result.Reason}
	}
	output, err := filepath.EvalSymlinks(result.TargetPath)
	if err == nil {
		var realTargetDir string
		realTargetDir, err = filepath.EvalSymlinks(targetDir)
		if err == nil && !fileutils.IsWithin(output, realTargetDir) {
			err = os.ErrPermission
		}
	}
	if info, statErr := os.Lstat(output); err != nil || statErr != nil || !info.Mode().IsRegular() {
		return converterRun{outcome: runStrayOutput, output: result.TargetPath}
	}
	if !c.producesType(output) {
		return converterRun{outcome: runUndeclaredType, output: output}
	}
	return converterRun{outcome: runMade, output: output}
}

// newInputConverters returns the input converters among runtimes, in order.
func newInputConverters(runtimes []*plugins.Runtime) []*inputConverter {
	converters := make([]*inputConverter, 0, len(runtimes))
	for _, rt := range runtimes {
		c := rt.Manifest().Capabilities.InputConverter
		if c == nil {
			continue
		}
		conv := &inputConverter{
			rt:          rt,
			cap:         c,
			key:         conversionKey(rt.Scope(), rt.PluginID()),
			sourceTypes: map[string]struct{}{},
			targetTypes: map[string]struct{}{},
		}
		for _, t := range c.SourceTypes {
			conv.sourceTypes[plugins.NormalizeExtension(t)] = struct{}{}
		}
		for _, t := range c.Targets() {
			conv.targetTypes[plugins.NormalizeExtension(t)] = struct{}{}
		}
		converters = append(converters, conv)
	}
	return converters
}

// producesType reports whether c declares the type of output, by its
// extension or by its File Type, so "kepub" covers a .kepub.epub file.
func (c *inputConverter) producesType(output string) bool {
	if _, ok := c.targetTypes[fileExtension(output)]; ok {
		return true
	}
	_, ok := c.targetTypes[models.FileTypeForPath(output)]
	return ok
}

// fileTypeOfExtension returns the File Type of a file with extension ext, as
// a converter's claims compare them.
func fileTypeOfExtension(ext string) string {
	return models.FileTypeForPath("file." + ext)
}

func conversionKey(scope, pluginID string) string {
	return scope + "/" + pluginID
}

// conversionRecords indexes the conversion records a pass reads and writes.
// It holds only the records for the paths the pass has looked at, and the
// records they came from, which load reads.
type conversionRecords struct {
	bySource map[string]*models.PluginConversion   // key + "\x00" + source path
	byOutput map[string][]*models.PluginConversion // output path
	loaded   map[string]struct{}
	seen     map[int]struct{}
}

func newConversionRecords() *conversionRecords {
	return &conversionRecords{
		bySource: map[string]*models.PluginConversion{},
		byOutput: map[string][]*models.PluginConversion{},
		loaded:   map[string]struct{}{},
		seen:     map[int]struct{}{},
	}
}

// load reads the stored records with paths as source or output, and those
// of the files they were converted from, back to the first source.
func (r *conversionRecords) load(ctx context.Context, svc *plugins.Service, paths []string) error {
	for len(paths) > 0 {
		var pending []string
		for _, p := range paths {
			if _, ok := r.loaded[p]; !ok {
				r.loaded[p] = struct{}{}
				pending = append(pending, p)
			}
		}
		if len(pending) == 0 {
			return nil
		}
		records, err := svc.ListConversionsForPaths(ctx, pending)
		if err != nil {
			return err
		}
		paths = nil
		for _, record := range records {
			if _, ok := r.seen[record.ID]; ok {
				continue
			}
			r.seen[record.ID] = struct{}{}
			r.put(record)
			paths = append(paths, record.SourcePath)
		}
	}
	return nil
}

func (r *conversionRecords) get(key, source string) *models.PluginConversion {
	return r.bySource[key+"\x00"+source]
}

func (r *conversionRecords) put(record *models.PluginConversion) {
	key := conversionKey(record.Scope, record.PluginID)
	if old := r.bySource[key+"\x00"+record.SourcePath]; old != nil && old.OutputPath != nil {
		outputs := r.byOutput[*old.OutputPath]
		for i, o := range outputs {
			if o == old {
				r.byOutput[*old.OutputPath] = append(outputs[:i:i], outputs[i+1:]...)
				break
			}
		}
	}
	r.bySource[key+"\x00"+record.SourcePath] = record
	if record.OutputPath != nil {
		r.byOutput[*record.OutputPath] = append(r.byOutput[*record.OutputPath], record)
	}
}

// producedBy reports whether the plugin key produced path, or any file path
// was converted from, by following the records back to the first source. A
// file that was already there under an output's name wasn't produced by the
// record's plugin, so it's still offered as a source of its own.
func (r *conversionRecords) producedBy(path, key string) bool {
	seen := map[string]struct{}{}
	pending := []string{path}
	for len(pending) > 0 {
		p := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		for _, record := range r.byOutput[p] {
			if record.FoundOutput() {
				continue
			}
			if conversionKey(record.Scope, record.PluginID) == key {
				return true
			}
			pending = append(pending, record.SourcePath)
		}
	}
	return false
}

// remembered reports whether record says the converter needn't be called
// again for a source with stat: the source is unchanged, and it was
// converted, or skipped by the converter's current attempt
// (plugins.ConversionAttempt.Skips), or the current attempt said it needs
// nothing (plugins.ConversionAttempt.Made). An output dropped as a
// duplicate is remembered the same way, but only while its type is still
// made from the source (duplicateClaimed), as a converter that only makes
// that type is called again once it isn't.
func (c *inputConverter) remembered(record *models.PluginConversion, stat os.FileInfo, duplicateClaimed bool) bool {
	if !sameSource(record, stat) {
		return false
	}
	switch record.Outcome {
	case models.PluginConversionConverted:
		return true
	case models.PluginConversionDeclined, models.PluginConversionTimedOut:
		return c.attempt.Skips(record)
	case models.PluginConversionNothingToDo:
		return c.attempt.Made(record)
	case models.PluginConversionDuplicate:
		return c.attempt.Made(record) && duplicateClaimed
	default:
		return false
	}
}

// sameSource reports whether record is of a source with stat's size and
// modification time.
func sameSource(record *models.PluginConversion, stat os.FileInfo) bool {
	return record != nil && record.SourceUnchanged(stat)
}

// fileExtension returns path's extension, lowercased and without the dot.
func fileExtension(path string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
}

// runInputConverters runs the library's input converters on files, the
// files a scan discovered or the monitor saw appear, and returns the files
// they produced beside their sources, which the caller scans like
// discovered files. A produced file goes back through the converters, up to
// maxChainedConversionRounds times, but never to a converter that produced
// it or a file it came from.
//
// Every attempt that returns is recorded, so a later pass skips a source
// whose size and modification time are unchanged when it was converted, or
// when it was declined or needed nothing and the plugin's code and settings
// are unchanged. An
// output of a type the plugin doesn't declare counts as declined. So does an
// output of a type another converter already made from the source, while
// one of the plugin's types still is (see remembered). A timeout
// is recorded too, and after plugins.MaxConversionTimeouts in a row it counts as
// declined. Other errors and failed moves are not recorded, so they are
// retried. Skipped sources log nothing.
//
// Passes run one at a time, so a scan and the monitor never convert the same
// source at once; each pass reads the records the one before it wrote.
//
// ignore, when set, is called with each output path before the output is
// moved into place, so the monitor doesn't take the move for a new file.
func (w *Worker) runInputConverters(ctx context.Context, libraryID int, files []string, log conversionLog, ignore func(path string)) []string {
	if w.pluginManager == nil || w.pluginService == nil || len(files) == 0 {
		return nil
	}
	runtimes, err := w.pluginManager.GetOrderedRuntimes(ctx, models.PluginHookInputConverter, libraryID)
	if err != nil {
		log.warn("failed to list input converters", logger.Data{"error": err.Error()})
		return nil
	}
	converters := newInputConverters(runtimes)

	// Most files no converter reads; don't touch the records for those.
	handled := files[:0:0]
	for _, path := range files {
		ext := fileExtension(path)
		for _, c := range converters {
			if c.handles(ext) {
				handled = append(handled, path)
				break
			}
		}
	}
	if len(handled) == 0 {
		return nil
	}

	for _, c := range converters {
		attempt, err := w.pluginService.CurrentConversionAttempt(ctx, c.rt)
		if err != nil {
			log.warn("converter: failed to read plugin settings", plugins.LogData(c.rt.Scope(), c.rt.PluginID(), logger.Data{"error": err.Error()}))
			return nil
		}
		c.attempt = attempt
	}

	w.conversionMu.Lock()
	defer w.conversionMu.Unlock()

	pass := &conversionPass{
		w:          w,
		converters: converters,
		records:    newConversionRecords(),
		claimed:    map[string]struct{}{},
		mislabeled: map[string]string{},
		log:        log,
		ignore:     ignore,
	}

	var produced []string
	round := handled
	for i := 0; i <= maxChainedConversionRounds && len(round) > 0; i++ {
		if err := pass.records.load(ctx, w.pluginService, round); err != nil {
			log.warn("converter: failed to load conversion records", logger.Data{"error": err.Error()})
			return produced
		}
		var next []string
		for _, path := range round {
			if ctx.Err() != nil {
				return produced
			}
			next = append(next, pass.convert(ctx, path)...)
		}
		produced = append(produced, next...)
		round = next
	}
	return produced
}

// conversionPass is one run of the conversion step over a set of files and
// everything they produce.
type conversionPass struct {
	w          *Worker
	converters []*inputConverter
	records    *conversionRecords
	// claimed holds source path + "\x00" + File Type for each type a
	// converter has already made from that source, so a later converter in
	// the order doesn't make the same type from it again.
	claimed map[string]struct{}
	// mislabeled holds, for each source with a built-in extension that was
	// checked, the MIME type detected when its contents don't match that
	// extension, or "" when they do.
	mislabeled map[string]string
	log        conversionLog
	ignore     func(path string)
}

// mislabeledType returns the MIME type of path when it has a built-in
// extension its contents don't match, or "" otherwise, detecting it once per
// pass. A file whose type can't be detected counts as mislabeled, as the
// scan turns it down too.
func (p *conversionPass) mislabeledType(path string) string {
	if mime, ok := p.mislabeled[path]; ok {
		return mime
	}
	mime, expected, err := checkExpectedMimeType(path)
	switch {
	case err != nil:
		mime = "unknown"
	case expected:
		mime = ""
	}
	p.mislabeled[path] = mime
	return mime
}

func (p *conversionPass) claim(source, outputPath string) {
	p.claimed[source+"\x00"+models.FileTypeForPath(outputPath)] = struct{}{}
}

// typeClaimed reports whether a file of fileType has been made from source
// already.
func (p *conversionPass) typeClaimed(source, fileType string) bool {
	_, ok := p.claimed[source+"\x00"+fileType]
	return ok
}

// allClaimed reports whether every File Type c may produce from source has
// been made from it already.
func (p *conversionPass) allClaimed(c *inputConverter, source string) bool {
	for t := range c.targetTypes {
		if _, ok := p.claimed[source+"\x00"+fileTypeOfExtension(t)]; !ok {
			return false
		}
	}
	return true
}

// convert offers path to each converter that handles it, in order, and
// returns the files they moved into the library.
func (p *conversionPass) convert(ctx context.Context, path string) []string {
	ext := fileExtension(path)
	var stat os.FileInfo
	var produced []string
	for _, c := range p.converters {
		if !c.handles(ext) || p.records.producedBy(path, c.key) {
			continue
		}
		if stat == nil {
			var err error
			stat, err = os.Stat(path)
			if err != nil || !stat.Mode().IsRegular() {
				// Gone since it was found, or a pipe or device, whose
				// reading could wait forever; nothing to convert.
				return produced
			}
		}
		// A remembered output is claimed before the converter is skipped
		// for its types being made, since what it made may be a type it
		// doesn't name, such as a KePub from a converter that declares epub.
		record := p.records.get(c.key, path)
		duplicateClaimed := record != nil && record.DuplicateType != nil && p.typeClaimed(path, *record.DuplicateType)
		if c.remembered(record, stat, duplicateClaimed) {
			if record.Outcome == models.PluginConversionConverted && record.OutputPath != nil {
				p.claim(path, *record.OutputPath)
			}
			continue
		}
		if p.allClaimed(c, path) {
			continue
		}
		// A file whose contents don't match its built-in extension, such as
		// a .cbz that is really a RAR, goes only to a converter that
		// declares what it really is. One that declares other MIME types
		// declines it in run, with the reason.
		if len(c.cap.MIMETypes) == 0 && p.mislabeledType(path) != "" {
			continue
		}
		if out, ok := p.run(ctx, c, path, stat); ok {
			produced = append(produced, out)
		}
	}
	return produced
}

// run calls one converter on path and returns the file it moved into the
// library, if any.
func (p *conversionPass) run(ctx context.Context, c *inputConverter, path string, stat os.FileInfo) (string, bool) {
	pluginID := c.rt.PluginID()
	record := &models.PluginConversion{
		Scope:            c.rt.Scope(),
		PluginID:         pluginID,
		SourcePath:       path,
		SourceSize:       stat.Size(),
		SourceModifiedAt: stat.ModTime(),
		PluginVersion:    c.attempt.Version,
		CodeHash:         c.attempt.CodeHash,
		SettingsHash:     c.attempt.SettingsHash,
		Outcome:          models.PluginConversionDeclined,
	}

	targetDir, err := os.MkdirTemp("", "shisho-convert-*")
	if err != nil {
		p.log.warn("converter: failed to create temp dir", plugins.LogData(record.Scope, pluginID, logger.Data{"path": path, "error": err.Error()}))
		return "", false
	}
	defer os.RemoveAll(targetDir)

	run := p.w.runConverter(ctx, c, path, targetDir)
	switch run.outcome {
	case runNoMIME:
		p.log.warn("converter: failed to detect MIME type", plugins.LogData(record.Scope, pluginID, logger.Data{"path": path, "error": run.err.Error()}))
		return "", false
	case runWrongMIME:
		// The plugin declines what it doesn't declare.
		p.log.info("converter declined file: its MIME type isn't one the plugin declares", plugins.LogData(record.Scope, pluginID, logger.Data{
			"path":       path,
			"mime_type":  run.mimeType,
			"mime_types": c.cap.MIMETypes,
		}))
		record.Reason = new("Its MIME type, " + run.mimeType + ", isn't one the plugin reads.")
		p.saveUnconverted(ctx, record)
		return "", false
	case runFailed:
		if errors.Is(run.err, plugins.ErrConverterTimedOut) {
			p.saveTimedOut(ctx, c, record, stat, run.err)
			return "", false
		}
		p.log.warn("converter failed", plugins.LogData(record.Scope, pluginID, logger.Data{"path": path, "error": run.err.Error()}))
		p.endTimeouts(ctx, c, path)
		return "", false
	case runNothingToDo:
		// A file with nothing to do is the common case, such as each
		// ordinary CBZ a comic converter is offered, so it adds no log line.
		record.Outcome = models.PluginConversionNothingToDo
		p.saveUnconverted(ctx, record)
		return "", false
	case runDeclined:
		// More about why may be in the plugin's shisho.log lines just
		// before this.
		data := plugins.LogData(record.Scope, pluginID, logger.Data{"path": path})
		if run.reason != "" {
			data["reason"] = run.reason
			record.Reason = &run.reason
		}
		p.log.info("converter declined file", data)
		p.saveUnconverted(ctx, record)
		return "", false
	case runStrayOutput:
		p.log.warn("converter output is not a file in its target directory, skipping", plugins.LogData(record.Scope, pluginID, logger.Data{
			"path":   path,
			"output": run.output,
		}))
		p.endTimeouts(ctx, c, path)
		return "", false
	case runUndeclaredType:
		p.log.warn("converter output has a type the plugin doesn't declare, skipping", plugins.LogData(record.Scope, pluginID, logger.Data{
			"path":         path,
			"output":       filepath.Base(run.output),
			"target_types": c.cap.Targets(),
		}))
		record.Reason = new("The plugin made " + filepath.Base(run.output) + ", which isn't a type it declares.")
		p.saveUnconverted(ctx, record)
		return "", false
	case runMade:
	}
	output := run.output

	// A converter that declares several types is offered the source until
	// each is made, so this one may return a type an earlier one made.
	if outputType := models.FileTypeForPath(output); p.typeClaimed(path, outputType) {
		p.log.info("converter output is a type already made from this file, skipping", plugins.LogData(record.Scope, pluginID, logger.Data{
			"path":   path,
			"output": filepath.Base(output),
		}))
		record.Outcome = models.PluginConversionDuplicate
		record.DuplicateType = &outputType
		record.Reason = new("The plugin made " + filepath.Base(output) + ", but another plugin already made that type from this file.")
		p.saveUnconverted(ctx, record)
		return "", false
	}

	previous := p.records.get(c.key, path)
	destPath, free := outputDestination(filepath.Join(filepath.Dir(path), filepath.Base(output)), previous)
	record.Outcome = models.PluginConversionConverted
	record.OutputPath = &destPath

	if !free {
		p.log.info("converter output already exists, skipping", plugins.LogData(record.Scope, pluginID, logger.Data{"source": path, "dest": destPath}))
		// A file there is found rather than made, unless it's the copy this
		// converter made from an earlier version of the source, as Shisho
		// placed it, or one from before Shisho kept track. That one is still
		// its output, so it isn't offered back to it, but it isn't a copy of
		// this version either: unknown, so the source isn't deleted for it.
		// It keeps its fingerprint, so replacing it later is still noticed.
		record.OutputPlaced = new(false)
		if existing, err := os.Lstat(destPath); err == nil && ownsOutputAt(previous, destPath, existing) {
			record.OutputPlaced = nil
			record.OutputSize, record.OutputModifiedAt = previous.OutputSize, previous.OutputModifiedAt
		}
		p.save(ctx, record)
		p.claim(path, destPath)
		return "", false
	}

	if p.ignore != nil {
		p.ignore(destPath)
	}
	// Never replaces a file that appeared at destPath since it was checked.
	// The attempt isn't recorded then, so the next Scan tries again.
	if err := fileutils.MoveNoReplace(output, destPath); err != nil {
		p.log.warn("converter: failed to move output", plugins.LogData(record.Scope, pluginID, logger.Data{
			"source": output,
			"dest":   destPath,
			"error":  err.Error(),
		}))
		p.endTimeouts(ctx, c, path)
		return "", false
	}

	record.OutputPlaced = new(true)
	if placed, err := os.Stat(destPath); err == nil {
		record.SetOutput(placed)
	}
	p.save(ctx, record)
	p.claim(path, destPath)
	p.log.info("converter produced file", plugins.LogData(record.Scope, pluginID, logger.Data{"source": path, "dest": destPath}))
	return destPath, true
}

// maxConvertedOutputNames bounds the numbered names tried for one output.
const maxConvertedOutputNames = 100

// convertedSuffixRE matches the " (converted)" or " (converted 2)" a copy's
// name ends with, before its extension.
var convertedSuffixRE = regexp.MustCompile(` \(converted(?: [0-9]+)?\)$`)

// outputDestination returns where an output named path goes, and whether
// that name is free. A file the converter didn't make that already has the
// name, such as a supplement Organize named after its Book's main file, is
// never taken for the copy: the copy goes beside it as "Name (converted)",
// then "Name (converted 2)" and so on. A name holding this source's earlier
// copy is still its own, and isn't free. With every name taken, path is
// returned, not free, and the output is discarded.
func outputDestination(path string, previous *models.PluginConversion) (string, bool) {
	usable := func(candidate string) (ok, free bool) {
		info, err := os.Lstat(candidate)
		if errors.Is(err, fs.ErrNotExist) {
			return true, true
		}
		return err == nil && ownsOutputAt(previous, candidate, info), false
	}
	if ok, free := usable(path); ok {
		return path, free
	}
	for n := 1; n <= maxConvertedOutputNames; n++ {
		candidate := convertedOutputName(path, n)
		if candidate == path {
			continue
		}
		if ok, free := usable(candidate); ok {
			return candidate, free
		}
	}
	return path, false
}

// ownsOutputAt reports whether info, the file at path, is the copy previous
// records there: the one Shisho placed, unchanged since, or one from before
// Shisho kept track, which counts as its own when there's no fingerprint to
// check it against.
func ownsOutputAt(previous *models.PluginConversion, path string, info os.FileInfo) bool {
	if !previous.PlacedOutputAt(path) {
		return false
	}
	if previous.OutputSize == nil {
		return previous.OutputPlaced == nil
	}
	return previous.OutputUnchanged(info)
}

// convertedOutputName returns path named as the nth fallback for a copy:
// " (converted)" before its extension for the first, " (converted n)" after.
// A " (converted)" the name already has is replaced, not repeated, and a
// KePub keeps its whole .kepub.epub.
func convertedOutputName(path string, n int) string {
	ext := models.FileExtensionForPath(path)
	stem := convertedSuffixRE.ReplaceAllString(strings.TrimSuffix(path, ext), "")
	if n == 1 {
		return stem + " (converted)" + ext
	}
	return fmt.Sprintf("%s (converted %d)%s", stem, n, ext)
}

// saveUnconverted records an attempt that made nothing: declined, timed out,
// or with nothing to do. An output the plugin made from the source before
// keeps its place in the record, so the plugin still isn't offered that
// file.
func (p *conversionPass) saveUnconverted(ctx context.Context, record *models.PluginConversion) {
	if previous := p.records.get(conversionKey(record.Scope, record.PluginID), record.SourcePath); previous != nil {
		record.OutputPath = previous.OutputPath
		record.OutputPlaced = previous.OutputPlaced
		record.OutputSize, record.OutputModifiedAt = previous.OutputSize, previous.OutputModifiedAt
	}
	p.save(ctx, record)
}

// saveTimedOut records an attempt that ran out of time, counting it with the
// timeouts in a row before it by the same code with the same settings on the
// same source. After plugins.MaxConversionTimeouts the source is skipped until one
// of those changes.
func (p *conversionPass) saveTimedOut(ctx context.Context, c *inputConverter, record *models.PluginConversion, stat os.FileInfo, err error) {
	record.Outcome = models.PluginConversionTimedOut
	record.Timeouts = 1
	if previous := p.records.get(c.key, record.SourcePath); previous != nil &&
		previous.Outcome == models.PluginConversionTimedOut && sameSource(previous, stat) && c.attempt.Made(previous) {
		record.Timeouts = previous.Timeouts + 1
	}
	reason := "The plugin ran out of time."
	if record.Timeouts > 1 {
		reason = fmt.Sprintf("The plugin ran out of time %d times in a row.", record.Timeouts)
	}
	record.Reason = &reason
	data := plugins.LogData(record.Scope, record.PluginID, logger.Data{"path": record.SourcePath, "error": err.Error(), "timeouts": record.Timeouts})
	if record.Timeouts >= plugins.MaxConversionTimeouts {
		data["retry"] = "after the file, the plugin, or its settings change"
	}
	p.log.warn("converter timed out", data)
	p.saveUnconverted(ctx, record)
}

// endTimeouts ends a run of timeouts on path after an attempt that failed
// some other way. The failure itself isn't recorded.
func (p *conversionPass) endTimeouts(ctx context.Context, c *inputConverter, path string) {
	previous := p.records.get(c.key, path)
	if previous == nil || previous.Outcome != models.PluginConversionTimedOut || previous.Timeouts == 0 {
		return
	}
	record := *previous
	record.Timeouts = 0
	p.save(ctx, &record)
}

// save stores record and adds it to the pass's index. A record that can't
// be stored only means the source is converted again next time.
func (p *conversionPass) save(ctx context.Context, record *models.PluginConversion) {
	p.records.put(record)
	if err := p.w.pluginService.SaveConversion(ctx, record); err != nil {
		p.log.warn("converter: failed to record conversion", plugins.LogData(record.Scope, record.PluginID, logger.Data{
			"path":  record.SourcePath,
			"error": err.Error(),
		}))
	}
}

// cleanupConversionRecords deletes the conversion records whose source sat
// under one of the library's paths and is gone from disk, along with any
// output it recorded. A record whose output is still there is kept, with the
// records before it in the chain, so no plugin is offered a file it made.
// scanned holds the paths the scan found, which exist without a stat.
func (w *Worker) cleanupConversionRecords(ctx context.Context, library *models.Library, scanned map[string]struct{}, log conversionLog) {
	if w.pluginService == nil {
		return
	}
	roots := make([]string, 0, len(library.LibraryPaths))
	for _, lp := range library.LibraryPaths {
		roots = append(roots, lp.Filepath)
	}
	records, err := w.pluginService.ListConversionsUnder(ctx, roots)
	if err != nil {
		log.warn("failed to load conversion records for cleanup", logger.Data{"error": err.Error()})
		return
	}
	exists := func(path string) bool {
		if _, ok := scanned[path]; ok {
			return true
		}
		_, err := os.Lstat(path)
		return !os.IsNotExist(err)
	}
	// A record stays while its source or output is on disk, and so do the
	// records of the files its source came from, so a surviving output's
	// whole chain is still known.
	byOutput := map[string][]*models.PluginConversion{}
	for _, record := range records {
		if record.OutputPath != nil {
			byOutput[*record.OutputPath] = append(byOutput[*record.OutputPath], record)
		}
	}
	keep := map[int]struct{}{}
	var pending []*models.PluginConversion
	for _, record := range records {
		if exists(record.SourcePath) || (record.OutputPath != nil && exists(*record.OutputPath)) {
			pending = append(pending, record)
		}
	}
	for len(pending) > 0 {
		record := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if _, ok := keep[record.ID]; ok {
			continue
		}
		keep[record.ID] = struct{}{}
		pending = append(pending, byOutput[record.SourcePath]...)
	}
	var gone []int
	for _, record := range records {
		if _, ok := keep[record.ID]; !ok {
			gone = append(gone, record.ID)
		}
	}
	if err := w.pluginService.DeleteConversions(ctx, gone); err != nil {
		log.warn("failed to delete conversion records", logger.Data{"error": err.Error()})
		return
	}
	if len(gone) > 0 {
		log.info("removed conversion records for missing sources", logger.Data{"count": len(gone)})
	}
}

// converterOnlyExtensions returns the extensions, lowercased and without the
// dot, that only input converters read. Scanning such a file can't import
// it, so the scan and the monitor leave it to the converters.
func (w *Worker) converterOnlyExtensions() map[string]struct{} {
	result := map[string]struct{}{}
	if w.pluginManager == nil {
		return result
	}
	parsers := w.pluginManager.RegisteredFileExtensions()
	for ext := range w.pluginManager.RegisteredConverterExtensions() {
		ext = plugins.NormalizeExtension(ext)
		if _, builtIn := extensionsToScan["."+ext]; builtIn {
			continue
		}
		if _, parsed := parsers[ext]; parsed {
			continue
		}
		result[ext] = struct{}{}
	}
	return result
}

// mislabeledTaker returns a func that reports whether one of the library's
// input converters declares both a file's extension and its detected MIME
// type. A file with a built-in extension whose contents don't match it, such
// as a .cbz that is really a RAR, can't be imported, but such a converter is
// offered it (ADR 0038). Without one, the file is turned down as before.
func (w *Worker) mislabeledTaker(ctx context.Context, libraryID int, log conversionLog) func(path, mimeType string) bool {
	none := func(string, string) bool { return false }
	if w.pluginManager == nil {
		return none
	}
	runtimes, err := w.pluginManager.GetOrderedRuntimes(ctx, models.PluginHookInputConverter, libraryID)
	if err != nil {
		log.warn("failed to list input converters", logger.Data{"error": err.Error()})
		return none
	}
	converters := newInputConverters(runtimes)
	return func(path, mimeType string) bool {
		ext := fileExtension(path)
		return slices.ContainsFunc(converters, func(c *inputConverter) bool {
			return c.handles(ext) && c.readsMIME(mimeType)
		})
	}
}
