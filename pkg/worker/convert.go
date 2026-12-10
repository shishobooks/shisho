package worker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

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

// maxConversionTimeouts is how many attempts in a row on one source may run
// out of time before the source is skipped like a declined one.
const maxConversionTimeouts = 3

// conversionLog receives the conversion step's log lines: the scan's job
// log, or the monitor's logger.
type conversionLog struct {
	info func(msg string, data logger.Data)
	warn func(msg string, data logger.Data)
}

// inputConverter is one input converter plugin as a conversion pass sees it.
type inputConverter struct {
	rt           *plugins.Runtime
	cap          *plugins.InputConverterCap
	key          string
	version      string
	codeHash     string
	settingsHash string
	sourceTypes  map[string]struct{}
	targetTypes  map[string]struct{}
}

func (c *inputConverter) handles(ext string) bool {
	_, ok := c.sourceTypes[ext]
	return ok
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
// was converted from, by following the records back to the first source.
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
// converted, or declined or timed out maxConversionTimeouts times in a row
// by the same plugin code with the same settings. An output dropped as a
// duplicate is remembered the same way, but only while a type the converter
// declares is still made from the source (claimed), as a converter that
// only makes that type is called again once it isn't.
func (c *inputConverter) remembered(record *models.PluginConversion, stat os.FileInfo, claimed bool) bool {
	if !sameSource(record, stat) {
		return false
	}
	switch record.Outcome {
	case models.PluginConversionConverted:
		return true
	case models.PluginConversionDeclined:
		return c.sameAttempt(record)
	case models.PluginConversionDuplicate:
		return c.sameAttempt(record) && claimed
	case models.PluginConversionTimedOut:
		return c.sameAttempt(record) && record.Timeouts >= maxConversionTimeouts
	default:
		return false
	}
}

// sameSource reports whether record is of a source with stat's size and
// modification time.
func sameSource(record *models.PluginConversion, stat os.FileInfo) bool {
	// The database keeps times to the microsecond.
	return record != nil && record.SourceSize == stat.Size() &&
		record.SourceModifiedAt.Truncate(time.Microsecond).Equal(stat.ModTime().Truncate(time.Microsecond))
}

// sameAttempt reports whether record was made by the converter's current
// code with its current settings. The version is checked too, since an
// update can change the version alone.
func (c *inputConverter) sameAttempt(record *models.PluginConversion) bool {
	return record.PluginVersion == c.version && record.CodeHash == c.codeHash && record.SettingsHash == c.settingsHash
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
// when it was declined and the plugin's code and settings are unchanged. An
// output of a type the plugin doesn't declare counts as declined. So does an
// output of a type another converter already made from the source, while
// one of the plugin's types still is (see remembered). A timeout
// is recorded too, and after maxConversionTimeouts in a row it counts as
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
			version:     rt.Manifest().Version,
			codeHash:    rt.CodeHash(),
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
		hash, err := w.pluginService.SettingsHash(ctx, c.rt.Scope(), c.rt.PluginID())
		if err != nil {
			log.warn("converter: failed to read plugin settings", logger.Data{"plugin": c.rt.PluginID(), "error": err.Error()})
			return nil
		}
		c.settingsHash = hash
	}

	w.conversionMu.Lock()
	defer w.conversionMu.Unlock()

	pass := &conversionPass{
		w:          w,
		converters: converters,
		records:    newConversionRecords(),
		claimed:    map[string]struct{}{},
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
	log     conversionLog
	ignore  func(path string)
}

func (p *conversionPass) claim(source, outputPath string) {
	p.claimed[source+"\x00"+models.FileTypeForPath(outputPath)] = struct{}{}
}

// isClaimed reports whether a file of outputPath's type has been made from
// source already.
func (p *conversionPass) isClaimed(source, outputPath string) bool {
	_, ok := p.claimed[source+"\x00"+models.FileTypeForPath(outputPath)]
	return ok
}

// anyClaimed reports whether a File Type c may produce has been made from
// source already. That includes KePub for a converter that declares epub,
// since producesType lets it make one.
func (p *conversionPass) anyClaimed(c *inputConverter, source string) bool {
	for t := range c.targetTypes {
		types := []string{fileTypeOfExtension(t)}
		if t == models.FileTypeEPUB {
			types = append(types, models.FileTypeKePub)
		}
		for _, fileType := range types {
			if _, ok := p.claimed[source+"\x00"+fileType]; ok {
				return true
			}
		}
	}
	return false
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
			if err != nil {
				// Gone since it was found; nothing to convert.
				return produced
			}
		}
		// A remembered output is claimed before the converter is skipped
		// for its types being made, since what it made may be a type it
		// doesn't name, such as a KePub from a converter that declares epub.
		record := p.records.get(c.key, path)
		if c.remembered(record, stat, p.anyClaimed(c, path)) {
			if record.Outcome == models.PluginConversionConverted && record.OutputPath != nil {
				p.claim(path, *record.OutputPath)
			}
			continue
		}
		if p.allClaimed(c, path) {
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
		PluginVersion:    c.version,
		CodeHash:         c.codeHash,
		SettingsHash:     c.settingsHash,
		Outcome:          models.PluginConversionDeclined,
	}

	if len(c.cap.MIMETypes) > 0 {
		mtype, err := mimetype.DetectFile(path)
		if err != nil {
			p.log.warn("converter: failed to detect MIME type", logger.Data{"plugin": pluginID, "path": path, "error": err.Error()})
			return "", false
		}
		match := false
		for _, allowed := range c.cap.MIMETypes {
			if mtype.Is(allowed) {
				match = true
				break
			}
		}
		if !match {
			// The plugin declines what it doesn't declare.
			p.log.info("converter declined file: its MIME type isn't one the plugin declares", logger.Data{
				"plugin":     pluginID,
				"path":       path,
				"mime_type":  mtype.String(),
				"mime_types": c.cap.MIMETypes,
			})
			record.Reason = new("Its MIME type, " + mtype.String() + ", isn't one the plugin reads.")
			p.saveDeclined(ctx, record)
			return "", false
		}
	}

	targetDir, err := os.MkdirTemp("", "shisho-convert-*")
	if err != nil {
		p.log.warn("converter: failed to create temp dir", logger.Data{"error": err.Error()})
		return "", false
	}
	defer os.RemoveAll(targetDir)

	result, err := p.w.pluginManager.RunInputConverter(ctx, c.rt, path, targetDir)
	if errors.Is(err, plugins.ErrConverterTimedOut) {
		p.saveTimedOut(ctx, c, record, stat, err)
		return "", false
	}
	if err != nil {
		p.log.warn("converter failed", logger.Data{"plugin": pluginID, "path": path, "error": err.Error()})
		p.endTimeouts(ctx, c, path)
		return "", false
	}

	if !result.Success || result.TargetPath == "" {
		// More about why may be in the plugin's shisho.log lines just
		// before this.
		data := logger.Data{"plugin": pluginID, "path": path}
		if result.Reason != "" {
			data["reason"] = result.Reason
			record.Reason = &result.Reason
		}
		p.log.info("converter declined file", data)
		p.saveDeclined(ctx, record)
		return "", false
	}

	// Only a file the converter wrote in its own directory is moved, never
	// one it names elsewhere on the server, directly or through a link.
	output, err := filepath.EvalSymlinks(result.TargetPath)
	if err == nil {
		var realTargetDir string
		realTargetDir, err = filepath.EvalSymlinks(targetDir)
		if err == nil && !fileutils.IsWithin(output, realTargetDir) {
			err = os.ErrPermission
		}
	}
	if info, statErr := os.Lstat(output); err != nil || statErr != nil || !info.Mode().IsRegular() {
		p.log.warn("converter output is not a file in its target directory, skipping", logger.Data{
			"plugin": pluginID,
			"path":   path,
			"output": result.TargetPath,
		})
		p.endTimeouts(ctx, c, path)
		return "", false
	}

	if !c.producesType(output) {
		p.log.warn("converter output has a type the plugin doesn't declare, skipping", logger.Data{
			"plugin":       pluginID,
			"path":         path,
			"output":       filepath.Base(output),
			"target_types": c.cap.Targets(),
		})
		record.Reason = new("The plugin made " + filepath.Base(output) + ", which isn't a type it declares.")
		p.saveDeclined(ctx, record)
		return "", false
	}

	// A converter that declares several types is offered the source until
	// each is made, so this one may return a type an earlier one made.
	if p.isClaimed(path, output) {
		p.log.info("converter output is a type already made from this file, skipping", logger.Data{
			"plugin": pluginID,
			"path":   path,
			"output": filepath.Base(output),
		})
		record.Outcome = models.PluginConversionDuplicate
		record.Reason = new("The plugin made " + filepath.Base(output) + ", but another plugin already made that type from this file.")
		p.saveDeclined(ctx, record)
		return "", false
	}

	destPath := filepath.Join(filepath.Dir(path), filepath.Base(output))
	record.Outcome = models.PluginConversionConverted
	record.OutputPath = &destPath

	if _, err := os.Stat(destPath); err == nil {
		p.log.info("converter output already exists, skipping", logger.Data{"plugin": pluginID, "source": path, "dest": destPath})
		p.save(ctx, record)
		p.claim(path, destPath)
		return "", false
	}

	if p.ignore != nil {
		p.ignore(destPath)
	}
	if err := fileutils.MoveFile(output, destPath); err != nil {
		p.log.warn("converter: failed to move output", logger.Data{
			"plugin": pluginID,
			"source": output,
			"dest":   destPath,
			"error":  err.Error(),
		})
		p.endTimeouts(ctx, c, path)
		return "", false
	}

	p.save(ctx, record)
	p.claim(path, destPath)
	p.log.info("converter produced file", logger.Data{"plugin": pluginID, "source": path, "dest": destPath})
	return destPath, true
}

// saveDeclined records a declined attempt. An output the plugin made from
// the source before keeps its place in the record, so the plugin still
// isn't offered that file.
func (p *conversionPass) saveDeclined(ctx context.Context, record *models.PluginConversion) {
	if previous := p.records.get(conversionKey(record.Scope, record.PluginID), record.SourcePath); previous != nil {
		record.OutputPath = previous.OutputPath
	}
	p.save(ctx, record)
}

// saveTimedOut records an attempt that ran out of time, counting it with the
// timeouts in a row before it by the same code with the same settings on the
// same source. After maxConversionTimeouts the source is skipped until one
// of those changes.
func (p *conversionPass) saveTimedOut(ctx context.Context, c *inputConverter, record *models.PluginConversion, stat os.FileInfo, err error) {
	record.Outcome = models.PluginConversionTimedOut
	record.Timeouts = 1
	if previous := p.records.get(c.key, record.SourcePath); previous != nil &&
		previous.Outcome == models.PluginConversionTimedOut && sameSource(previous, stat) && c.sameAttempt(previous) {
		record.Timeouts = previous.Timeouts + 1
	}
	reason := "The plugin ran out of time."
	if record.Timeouts > 1 {
		reason = fmt.Sprintf("The plugin ran out of time %d times in a row.", record.Timeouts)
	}
	record.Reason = &reason
	data := logger.Data{"plugin": record.PluginID, "path": record.SourcePath, "error": err.Error(), "timeouts": record.Timeouts}
	if record.Timeouts >= maxConversionTimeouts {
		data["retry"] = "after the file, the plugin, or its settings change"
	}
	p.log.warn("converter timed out", data)
	p.saveDeclined(ctx, record)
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
		p.log.warn("converter: failed to record conversion", logger.Data{
			"plugin": record.PluginID,
			"path":   record.SourcePath,
			"error":  err.Error(),
		})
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
