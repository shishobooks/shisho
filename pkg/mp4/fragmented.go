package mp4

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"time"

	gomp4 "github.com/abema/go-mp4"
	"github.com/pkg/errors"
)

// FragmentedAudio is a fragmented MP4's audio, copied by CopyFragments to
// the start of an ordinary MP4 that WriteIndex completes. Together they turn
// what ffmpeg writes to a pipe into the layout every M4B has, front to back:
// each fragment's audio as its own mdat as it arrives, then one moov that
// indexes them all. Only the index is held in memory.
type FragmentedAudio struct {
	// mvhd and trak are the source's boxes: trak has the codec's setup and
	// an empty sample table.
	mvhd, trak []byte
	timescale  uint32
	trackID    uint32
	// defaults apply to a fragment that doesn't say its own (trex).
	defaults sampleDefaults

	sizes []uint32
	// deltas are how long each sample lasts, as runs of equal ones.
	deltas []sampleRun
	// syncSamples are the samples a player can start at, counted from 1,
	// and allSync whether every one is.
	syncSamples []uint32
	allSync     bool
	chunks      []audioChunk
	// start is when the first sample plays in the source's time, and next
	// when the sample after the last one copied would.
	start, next uint64
	// priming is how much of the audio, in its timescale, is the encoder's
	// priming, for an edit list to skip when the source has none.
	priming uint64

	written int64
}

type sampleDefaults struct{ duration, size, flags uint32 }

type sampleRun struct{ count, delta uint32 }

type audioChunk struct {
	offset  int64
	samples uint32
}

// audioFragment is a moof: the samples of the mdat after it.
type audioFragment struct {
	time       uint64
	dataOffset int64
	size       int64
	samples    []fragmentSample
}

type fragmentSample struct{ duration, size, flags uint32 }

// sampleIsNonSync marks a sample that can't be decoded without those before
// it.
const sampleIsNonSync = 0x00010000

// CopyFragments reads a fragmented MP4 holding one track from r, until it
// ends, and writes its audio to w as the start of an ordinary MP4. WriteIndex
// writes the rest. It returns io.ErrUnexpectedEOF when r ends inside a box.
func CopyFragments(ctx context.Context, w io.Writer, r io.Reader) (*FragmentedAudio, error) {
	a := &FragmentedAudio{allSync: true}
	r = &contextReader{ctx: ctx, r: r}
	buffer := make([]byte, copyBufferSize)
	var fragment *audioFragment
	for {
		header, boxType, size, err := readBoxHeader(r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch boxType {
		case "moov":
			body, err := readBoxBody(r, size)
			if err != nil {
				return nil, err
			}
			if err := a.readSetup(body); err != nil {
				return nil, err
			}
			if err := a.write(w, buildBox("ftyp", fileTypeBrands)); err != nil {
				return nil, err
			}
		case "moof":
			if a.trak == nil {
				return nil, errors.New("a fragment comes before the moov")
			}
			body, err := readBoxBody(r, size)
			if err != nil {
				return nil, err
			}
			if fragment, err = a.readFragment(buildBox("moof", body)); err != nil {
				return nil, err
			}
			fragment.size = header + size
		case "mdat":
			if fragment == nil {
				return nil, errors.New("an mdat has no fragment before it")
			}
			if fragment.dataOffset != fragment.size+header {
				return nil, errors.New("a fragment's samples don't start its mdat")
			}
			if err := a.addFragment(fragment, size); err != nil {
				return nil, err
			}
			if err := a.copyAudio(w, r, size, buffer); err != nil {
				return nil, err
			}
			fragment = nil
		default:
			if _, err := io.CopyN(io.Discard, r, size); err != nil {
				return nil, unexpectedEOF(err)
			}
		}
	}
	if len(a.sizes) == 0 {
		return nil, errors.New("the fragmented MP4 holds no audio")
	}
	return a, nil
}

// fileTypeBrands is the ftyp content of an ordinary MP4: the brands ffmpeg
// writes.
var fileTypeBrands = []byte("isom\x00\x00\x02\x00isomiso2mp41")

// contextReader stops a read once ctx ends.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, errors.WithStack(err)
	}
	return c.r.Read(p)
}

// readBoxHeader reads the next box's header and returns its length, the
// box's type, and how much content follows. It returns io.EOF when there is
// no other box.
func readBoxHeader(r io.Reader) (header int64, boxType string, size int64, err error) {
	var buf [16]byte
	if _, err := io.ReadFull(r, buf[:8]); err != nil {
		return 0, "", 0, errors.WithStack(err)
	}
	header = 8
	size = int64(binary.BigEndian.Uint32(buf[:4]))
	if size == 1 {
		if _, err := io.ReadFull(r, buf[8:]); err != nil {
			return 0, "", 0, unexpectedEOF(err)
		}
		large := binary.BigEndian.Uint64(buf[8:])
		if large > math.MaxInt64 {
			return 0, "", 0, errors.New("box size exceeds supported file size")
		}
		header, size = 16, int64(large)
	}
	if size < header {
		return 0, "", 0, errors.New("invalid box size")
	}
	return header, string(buf[4:8]), size - header, nil
}

// readBoxBody reads a box that has to be held whole.
func readBoxBody(r io.Reader, size int64) ([]byte, error) {
	if size > maxInMemoryMoovSize {
		return nil, errors.Errorf("box exceeds %d-byte safety limit", maxInMemoryMoovSize)
	}
	var body bytes.Buffer
	if _, err := io.CopyN(&body, r, size); err != nil {
		return nil, unexpectedEOF(err)
	}
	return body.Bytes(), nil
}

// unexpectedEOF is err for a read inside a box, where the end is early.
func unexpectedEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return errors.WithStack(io.ErrUnexpectedEOF)
	}
	return errors.WithStack(err)
}

func (a *FragmentedAudio) write(w io.Writer, p []byte) error {
	n, err := w.Write(p)
	a.written += int64(n)
	return errors.WithStack(err)
}

// readSetup reads the moov's content: the track's setup, and what its
// fragments leave out.
func (a *FragmentedAudio) readSetup(moov []byte) error {
	boxes, err := childBoxes(moov)
	if err != nil {
		return err
	}
	for _, b := range boxes {
		box := moov[b.start:b.end]
		switch b.typ {
		case "mvhd":
			a.mvhd = bytes.Clone(box)
		case "trak":
			if a.trak != nil {
				return errors.New("the fragmented MP4 has more than one track")
			}
			a.trak = bytes.Clone(box)
		case "mvex":
			if err := a.readDefaults(box); err != nil {
				return err
			}
		}
	}
	if len(a.mvhd) < minMvhdSize || a.trak == nil {
		return errors.New("the fragmented MP4 has no track")
	}
	id, ok := tkhdTrackID(a.trak)
	if !ok {
		return errors.New("the fragmented MP4's track has no ID")
	}
	a.trackID = id
	mdhd, err := findBox(a.trak, "mdia", "mdhd")
	if err != nil {
		return err
	}
	if a.timescale = parseMdhdTimescale(mdhd); a.timescale == 0 {
		return errors.New("the fragmented MP4's track has no timescale")
	}
	return nil
}

// minMvhdSize is how long an mvhd is at least, its header included.
const minMvhdSize = 108

func (a *FragmentedAudio) readDefaults(mvex []byte) error {
	_, err := gomp4.ReadBoxStructure(bytes.NewReader(mvex), func(h *gomp4.ReadHandle) (any, error) {
		if h.BoxInfo.Type == gomp4.BoxTypeMvex() {
			return h.Expand()
		}
		if h.BoxInfo.Type != gomp4.BoxTypeTrex() {
			return nil, nil
		}
		payload, _, err := h.ReadPayload()
		if trex, ok := payload.(*gomp4.Trex); ok {
			a.defaults = sampleDefaults{trex.DefaultSampleDuration, trex.DefaultSampleSize, trex.DefaultSampleFlags}
		}
		return nil, err
	})
	return errors.WithStack(err)
}

// findBox returns the box inside parent reached by the types in path.
func findBox(parent []byte, path ...string) ([]byte, error) {
	for _, typ := range path {
		boxes, err := childBoxes(parent[8:])
		if err != nil {
			return nil, err
		}
		found := false
		for _, b := range boxes {
			if b.typ == typ {
				parent, found = parent[8+b.start:8+b.end], true
				break
			}
		}
		if !found {
			return nil, errors.Errorf("%s box not found", typ)
		}
	}
	return parent, nil
}

// readFragment reads a moof's samples.
func (a *FragmentedAudio) readFragment(moof []byte) (*audioFragment, error) {
	fragment := &audioFragment{time: a.next, dataOffset: -1}
	defaults := a.defaults
	_, err := gomp4.ReadBoxStructure(bytes.NewReader(moof), func(h *gomp4.ReadHandle) (any, error) {
		switch h.BoxInfo.Type {
		case gomp4.BoxTypeMoof(), gomp4.BoxTypeTraf():
			return h.Expand()
		case gomp4.BoxTypeTfhd(), gomp4.BoxTypeTfdt(), gomp4.BoxTypeTrun():
		default:
			return nil, nil
		}
		payload, _, err := h.ReadPayload()
		if err != nil {
			return nil, err
		}
		switch box := payload.(type) {
		case *gomp4.Tfhd:
			if box.TrackID != a.trackID {
				return nil, errors.New("a fragment belongs to another track")
			}
			if box.CheckFlag(gomp4.TfhdDefaultSampleDurationPresent) {
				defaults.duration = box.DefaultSampleDuration
			}
			if box.CheckFlag(gomp4.TfhdDefaultSampleSizePresent) {
				defaults.size = box.DefaultSampleSize
			}
			if box.CheckFlag(gomp4.TfhdDefaultSampleFlagsPresent) {
				defaults.flags = box.DefaultSampleFlags
			}
		case *gomp4.Tfdt:
			fragment.time = box.GetBaseMediaDecodeTime()
		case *gomp4.Trun:
			return nil, fragment.addRun(box, defaults)
		}
		return nil, nil
	})
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if len(fragment.samples) == 0 {
		return nil, errors.New("a fragment has no samples")
	}
	return fragment, nil
}

// maxFragmentSamples bounds a fragment whose samples' sizes all come from a
// default, so its count isn't backed by data.
const maxFragmentSamples = 1 << 20

func (f *audioFragment) addRun(run *gomp4.Trun, defaults sampleDefaults) error {
	if f.dataOffset >= 0 {
		return errors.New("a fragment has more than one run of samples")
	}
	if !run.CheckFlag(0x000001) {
		return errors.New("a fragment doesn't say where its samples start")
	}
	if run.SampleCount > maxFragmentSamples {
		return errors.New("a fragment has too many samples")
	}
	f.dataOffset = int64(run.DataOffset)
	for i := range run.SampleCount {
		sample := fragmentSample(defaults)
		if i == 0 && run.CheckFlag(0x000004) {
			sample.flags = run.FirstSampleFlags
		}
		if int(i) < len(run.Entries) {
			entry := run.Entries[i]
			if run.CheckFlag(0x000100) {
				sample.duration = entry.SampleDuration
			}
			if run.CheckFlag(0x000200) {
				sample.size = entry.SampleSize
			}
			if run.CheckFlag(0x000400) {
				sample.flags = entry.SampleFlags
			}
		}
		f.samples = append(f.samples, sample)
	}
	return nil
}

// addFragment indexes a fragment's samples, whose mdat holds size bytes and
// is written next.
func (a *FragmentedAudio) addFragment(f *audioFragment, size int64) error {
	var total int64
	for _, s := range f.samples {
		total += int64(s.size)
	}
	if total != size {
		return errors.Errorf("a fragment lists %d bytes of samples and holds %d", total, size)
	}
	if len(a.sizes) == 0 {
		a.start, a.next = f.time, f.time
	}
	a.retimeLast(f.time)

	for _, s := range f.samples {
		a.sizes = append(a.sizes, s.size)
		a.addDelta(s.duration)
		a.next += uint64(s.duration)
		if s.flags&sampleIsNonSync != 0 {
			a.allSync = false
		} else {
			// #nosec G115 -- far more samples than fit in memory.
			a.syncSamples = append(a.syncSamples, uint32(len(a.sizes)))
		}
	}
	header := int64(8)
	if size > math.MaxUint32-8 {
		header = 16
	}
	// #nosec G115 -- bounded by maxFragmentSamples.
	a.chunks = append(a.chunks, audioChunk{offset: a.written + header, samples: uint32(len(f.samples))})
	return nil
}

// retimeLast makes the last sample last until the next fragment's start,
// which it only guesses at before that fragment comes: the Tracks of a join
// overlap or leave a gap where they meet.
func (a *FragmentedAudio) retimeLast(start uint64) {
	if len(a.deltas) == 0 || start == a.next {
		return
	}
	last := &a.deltas[len(a.deltas)-1]
	delta := last.delta
	last.count--
	if last.count == 0 {
		a.deltas = a.deltas[:len(a.deltas)-1]
	}
	at := a.next - uint64(delta)
	delta = 1
	if start > at {
		// #nosec G115 -- clamped to MaxUint32.
		delta = uint32(min(start-at, math.MaxUint32))
	}
	a.addDelta(delta)
	a.next = at + uint64(delta)
}

func (a *FragmentedAudio) addDelta(delta uint32) {
	if n := len(a.deltas); n > 0 && a.deltas[n-1].delta == delta {
		a.deltas[n-1].count++
		return
	}
	a.deltas = append(a.deltas, sampleRun{count: 1, delta: delta})
}

// copyAudio writes an mdat of size bytes read from r.
func (a *FragmentedAudio) copyAudio(w io.Writer, r io.Reader, size int64, buffer []byte) error {
	header := make([]byte, 8, 16)
	copy(header[4:], "mdat")
	if size > math.MaxUint32-8 {
		binary.BigEndian.PutUint32(header, 1)
		// #nosec G115 -- size is positive.
		header = binary.BigEndian.AppendUint64(header, uint64(size)+16)
	} else {
		binary.BigEndian.PutUint32(header, uint32(size)+8) //nolint:gosec // checked just above
	}
	if err := a.write(w, header); err != nil {
		return err
	}
	n, err := io.CopyBuffer(w, io.LimitReader(r, size), buffer)
	a.written += n
	if err != nil {
		return errors.WithStack(err)
	}
	if n < size {
		return errors.WithStack(io.ErrUnexpectedEOF)
	}
	return nil
}

// AudioDuration is how much audio was copied. A sample lasting more than
// twice as long as most do is a gap, where part of a damaged input was
// skipped, and counts as an ordinary one.
func (a *FragmentedAudio) AudioDuration() time.Duration {
	counts := map[uint32]uint64{}
	var usual uint32
	for _, run := range a.deltas {
		counts[run.delta] += uint64(run.count)
		if counts[run.delta] > counts[usual] {
			usual = run.delta
		}
	}
	var units uint64
	for _, run := range a.deltas {
		delta := uint64(run.delta)
		if delta > 2*uint64(usual) {
			delta = uint64(usual)
		}
		units += uint64(run.count) * delta
	}
	return time.Duration(float64(units) / float64(a.timescale) * float64(time.Second))
}

// WriteIndex completes the MP4 CopyFragments started, with metadata's tags,
// cover and chapters. Call it once, with the same writer.
func (a *FragmentedAudio) WriteIndex(w io.Writer, metadata *Metadata) error {
	movieTimescale := binary.BigEndian.Uint32(a.mvhd[20:24])
	if a.mvhd[8] == 1 {
		movieTimescale = binary.BigEndian.Uint32(a.mvhd[28:32])
	}
	edits, movieDuration := a.buildEdits(movieTimescale)
	trackDuration := movieDuration

	chapterTrackID := uint32(0)
	var chapterTrak []byte
	if len(metadata.Chapters) > 0 {
		chapterTrackID = a.trackID + 1
		var samples []byte
		var length uint64
		chapterTrak, samples, length = buildChapterTrak(chapterTrackID, metadata.Chapters, movieTimescale, a.written+8)
		if err := a.write(w, buildBox("mdat", samples)); err != nil {
			return err
		}
		movieDuration = max(movieDuration, length)
	}

	trak, err := a.buildTrak(edits, trackDuration, chapterTrackID)
	if err != nil {
		return err
	}
	mvhd := setHeaderDuration(a.mvhd, 24, 32, movieDuration)
	binary.BigEndian.PutUint32(mvhd[len(mvhd)-4:], max(a.trackID, chapterTrackID)+1)

	moov := buildBox("moov", bytes.Join([][]byte{mvhd, trak, chapterTrak, buildUdta(metadata)}, nil))
	if int64(len(moov)) > maxInMemoryMoovSize {
		return errors.Errorf("moov box exceeds %d-byte safety limit", maxInMemoryMoovSize)
	}
	return a.write(w, moov)
}

// buildTrak returns the audio track with its durations, edit list and sample
// table filled in, referring to the chapter track unless its ID is 0.
// duration is in the movie's timescale.
func (a *FragmentedAudio) buildTrak(edits []byte, duration uint64, chapterTrackID uint32) ([]byte, error) {
	return rebuildBox(a.trak, func(typ string, box []byte) ([]byte, error) {
		switch typ {
		case "tkhd":
			box = setHeaderDuration(box, 28, 36, duration)
			if chapterTrackID != 0 {
				ref := buildBox("chap", binary.BigEndian.AppendUint32(nil, chapterTrackID))
				box = append(box, buildBox("tref", ref)...)
			}
			return box, nil
		case "edts":
			return edits, nil
		case "mdia":
			return rebuildBox(box, func(typ string, box []byte) ([]byte, error) {
				switch typ {
				case "mdhd":
					return setHeaderDuration(box, 24, 32, a.next-a.start), nil
				case "minf":
					return rebuildBox(box, func(typ string, box []byte) ([]byte, error) {
						if typ == "stbl" {
							return a.buildSampleTable(box)
						}
						return box, nil
					})
				}
				return box, nil
			})
		}
		return box, nil
	})
}

// rebuildBox rebuilds a container box with each child replaced by what
// replace returns for it.
func rebuildBox(box []byte, replace func(typ string, box []byte) ([]byte, error)) ([]byte, error) {
	boxes, err := childBoxes(box[8:])
	if err != nil {
		return nil, err
	}
	var content []byte
	for _, b := range boxes {
		child, err := replace(b.typ, box[8+b.start:8+b.end])
		if err != nil {
			return nil, err
		}
		content = append(content, child...)
	}
	return buildBox(string(box[4:8]), content), nil
}

// setHeaderDuration returns a copy of an mvhd, tkhd or mdhd box lasting
// duration, whose field is at offset v0 in a version 0 box and v1 in a
// version 1 box. A version 0 box's times are 32-bit, which audio at 44.1 kHz
// outgrows in 27 hours, so a longer one becomes version 1.
func setHeaderDuration(box []byte, v0, v1 int, duration uint64) []byte {
	if box[8] == 0 && duration <= math.MaxUint32 {
		box = bytes.Clone(box)
		binary.BigEndian.PutUint32(box[v0:], uint32(duration))
		return box
	}
	if box[8] == 0 {
		// Creation and modification times, then whatever is between them
		// and the duration, then what follows it.
		content := append([]byte{1}, box[9:12]...)
		content = binary.BigEndian.AppendUint64(content, uint64(binary.BigEndian.Uint32(box[12:])))
		content = binary.BigEndian.AppendUint64(content, uint64(binary.BigEndian.Uint32(box[16:])))
		content = append(content, box[20:v0]...)
		content = binary.BigEndian.AppendUint64(content, duration)
		content = append(content, box[v0+4:]...)
		return buildBox(string(box[4:8]), content)
	}
	box = bytes.Clone(box)
	binary.BigEndian.PutUint64(box[v1:], duration)
	return box
}

// SkipPriming has the index skip the first samples of the audio, at
// sampleRate, as its encoder's priming, where the source's edit list plays
// it from the start: audio copied from raw AAC can't say to skip any.
func (a *FragmentedAudio) SkipPriming(samples, sampleRate uint32) {
	a.priming = scaleUnits(uint64(samples), sampleRate, a.timescale)
}

// buildEdits returns the track's edit list, or nil without one, and how long
// the track plays in movieTimescale. ffmpeg writes an empty edit for audio
// that starts late, if it does, then one that skips the encoder's priming
// and plays the rest. It can't know how long the rest is, so that is filled
// in here.
func (a *FragmentedAudio) buildEdits(movieTimescale uint32) (edts []byte, duration uint64) {
	media := a.next - a.start
	whole := scaleUnits(media, a.timescale, movieTimescale)
	elst, err := findBox(a.trak, "edts", "elst")
	if err != nil || len(elst) < 16 {
		return nil, whole
	}
	count := int(binary.BigEndian.Uint32(elst[12:]))
	entry := 12
	if elst[8] == 1 {
		entry = 20
	}
	entries := elst[16:]
	if count == 0 || len(entries) != count*entry {
		return nil, whole
	}

	content := append([]byte{1, 0, 0, 0}, elst[12:16]...)
	for i := range count {
		edit := entries[i*entry : (i+1)*entry]
		var length uint64
		var start int64
		if elst[8] == 1 {
			length = binary.BigEndian.Uint64(edit)
			start = int64(binary.BigEndian.Uint64(edit[8:])) //nolint:gosec // a signed field
		} else {
			length = uint64(binary.BigEndian.Uint32(edit))
			start = int64(int32(binary.BigEndian.Uint32(edit[4:]))) //nolint:gosec // a signed field
		}
		if i == count-1 {
			if start == 0 {
				start = int64(a.priming) //nolint:gosec // less than media, as checked below
			}
			if start < 0 || uint64(start) >= media {
				return nil, whole
			}
			length = scaleUnits(media-uint64(start), a.timescale, movieTimescale)
		}
		duration += length
		content = binary.BigEndian.AppendUint64(content, length)
		content = binary.BigEndian.AppendUint64(content, uint64(start)) //nolint:gosec // as it was read
		content = append(content, edit[entry-4:]...)
	}
	return buildBox("edts", buildBox("elst", content)), duration
}

// buildSampleTable returns the stbl with the source's sample description and
// tables of the samples copied.
func (a *FragmentedAudio) buildSampleTable(stbl []byte) ([]byte, error) {
	stsd, err := findBox(stbl, "stsd")
	if err != nil {
		return nil, err
	}
	content := bytes.Clone(stsd)

	stts := tableHeader(len(a.deltas))
	for _, run := range a.deltas {
		stts = binary.BigEndian.AppendUint32(stts, run.count)
		stts = binary.BigEndian.AppendUint32(stts, run.delta)
	}
	content = append(content, buildBox("stts", stts)...)

	if !a.allSync {
		stss := tableHeader(len(a.syncSamples))
		for _, n := range a.syncSamples {
			stss = binary.BigEndian.AppendUint32(stss, n)
		}
		content = append(content, buildBox("stss", stss)...)
	}

	// A run of chunks with as many samples each is one entry, naming its
	// first chunk.
	var runs int
	var entries []byte
	var samples uint32
	for i, chunk := range a.chunks {
		if chunk.samples == samples {
			continue
		}
		samples = chunk.samples
		runs++
		// #nosec G115 -- far fewer chunks than samples.
		entries = binary.BigEndian.AppendUint32(entries, uint32(i+1))
		entries = binary.BigEndian.AppendUint32(entries, samples)
		entries = binary.BigEndian.AppendUint32(entries, 1)
	}
	content = append(content, buildBox("stsc", append(tableHeader(runs), entries...))...)

	// The zero before the count says each sample's size follows.
	stsz := append([]byte{0, 0, 0, 0}, tableHeader(len(a.sizes))...)
	for _, size := range a.sizes {
		stsz = binary.BigEndian.AppendUint32(stsz, size)
	}
	content = append(content, buildBox("stsz", stsz)...)

	offsets := tableHeader(len(a.chunks))
	offsetsType := "stco"
	if a.chunks[len(a.chunks)-1].offset > math.MaxUint32 {
		offsetsType = "co64"
	}
	for _, chunk := range a.chunks {
		if offsetsType == "co64" {
			// #nosec G115 -- offsets are positive.
			offsets = binary.BigEndian.AppendUint64(offsets, uint64(chunk.offset))
		} else {
			// #nosec G115 -- the last, largest offset fits.
			offsets = binary.BigEndian.AppendUint32(offsets, uint32(chunk.offset))
		}
	}
	return buildBox("stbl", append(content, buildBox(offsetsType, offsets)...)), nil
}

// tableHeader starts a sample table of count entries: version 0, no flags,
// and the count.
func tableHeader(count int) []byte {
	// #nosec G115 -- tables hold at most one entry per sample.
	return binary.BigEndian.AppendUint32([]byte{0, 0, 0, 0}, uint32(count))
}

// scaleUnits converts a time between timescales.
func scaleUnits(units uint64, from, to uint32) uint64 {
	return uint64(math.Round(float64(units) / float64(from) * float64(to)))
}

// buildUdta builds the user data box: the tags, and the Nero chapter list.
func buildUdta(metadata *Metadata) []byte {
	return buildBox("udta", append(buildMeta(metadata), buildChpl(metadata.Chapters)...))
}

// buildMeta builds the meta box holding the tags, with the iTunes handler
// players look for.
func buildMeta(metadata *Metadata) []byte {
	handler := make([]byte, 25)
	copy(handler[8:], "mdirappl")
	meta := append([]byte{0, 0, 0, 0}, buildBox("hdlr", handler)...)
	return buildBox("meta", append(meta, buildIlst(metadata)...))
}
