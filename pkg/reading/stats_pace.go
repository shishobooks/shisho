package reading

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
)

// The one rule for pace, wherever it shows (a Session, a Read-through,
// Reading Stats, on the web and in the apps): once the user has
// minNormSessions timed Sessions of a kind, every timed Session of it that
// moved forward and isn't an outlier counts, and whatever counts shows a
// pace. Nothing hides a pace that counts, such as a minimum length, and
// nothing shows one that doesn't.
//
// A skip ahead, such as a jump through the contents, counts a stretch of a
// book as read in seconds, and a book left open while away counts time with
// no reading. Rather than guess how fast people read, each user's own timed
// Sessions say what's normal for them: Tukey's outer fences on the log of
// their paces, the quartiles widened by fenceSpreads times the distance
// between them, with each Session weighted by its time. A Session outside
// the fences is an outlier. In ReadingStatsTotals.WordsRead, a skip's time
// counts at the user's average pace over the Sessions inside the fences, and
// a slow Session counts what it covered, which was real progress.
const (
	fenceSpreads = 3
	// minNormSessions is how many timed Sessions of a kind it takes to
	// judge what's normal. With fewer, every Session counts in full toward
	// Words read, and the kind shows no pace, since a skip would skew it.
	minNormSessions = 5
)

// minLogSpread floors the distance between quartiles at 10%, so a user
// whose Sessions nearly all ran at one pace doesn't get fences at that pace.
var minLogSpread = math.Log(1.1)

// paceKind is the kind of length a Session covers. Comics and PDFs are both
// pages, but read at such different paces that each is judged on its own.
type paceKind int

const (
	paceWords paceKind = iota
	paceComicPages
	pacePDFPages
	paceAudio
	paceKinds
)

// paceSample is what one Session covered of its File and the time it took.
type paceSample struct {
	kind    paceKind
	covered float64
	seconds float64
	timed   bool
}

// sampleOf is s's sample, and false for a Session that didn't move forward
// or whose File's length is unknown, or gone.
func sampleOf(s statsSession) (paceSample, bool) {
	progress := s.EndPercentage - s.StartPercentage
	if progress <= 0 || s.FileType == nil {
		return paceSample{}, false
	}
	sample := paceSample{
		seconds: float64(max(s.Duration, 0)),
		// Measured time, or a Kobo's own count of reading minutes.
		// KOReader without the plugin guesses its time from when it synced.
		timed: s.Measured || s.Source == models.ReadingSourceKobo,
	}
	var length float64
	switch fileType := *s.FileType; {
	case models.IsReflowableFileType(fileType) && s.WordCount != nil && *s.WordCount > 0:
		sample.kind, length = paceWords, float64(*s.WordCount)
	case models.IsPageBasedFileType(fileType) && s.PageCount != nil && *s.PageCount > 0:
		sample.kind, length = paceComicPages, float64(*s.PageCount)
		if fileType == models.FileTypePDF {
			sample.kind = pacePDFPages
		}
		// Shisho's own page readers, on the web and in the app, save their
		// place as the 0-based page over the last page, so their percentage
		// spans one page fewer than the File has.
		if s.Source == models.ReadingSourceWebReader || s.Source == models.ReadingSourceShishoApp {
			length = max(length-1, 1)
		}
	case models.IsAudiobookFileType(fileType) && s.AudioSeconds != nil && *s.AudioSeconds > 0:
		sample.kind, length = paceAudio, *s.AudioSeconds
	default:
		return paceSample{}, false
	}
	sample.covered = progress * length
	return sample, true
}

// pacePoint is one timed Session's log pace, weighted by its seconds.
type pacePoint struct {
	logPace, seconds, covered float64
}

// weightedQuantile is the log pace at fraction q of points' total time,
// points sorted by pace.
func weightedQuantile(points []pacePoint, q float64) float64 {
	total := 0.0
	for _, p := range points {
		total += p.seconds
	}
	cum := 0.0
	for _, p := range points {
		cum += p.seconds
		if cum >= total*q {
			return p.logPace
		}
	}
	return points[len(points)-1].logPace
}

// paceNorm is what's normal for the user in one kind, in length per second:
// the slowest and fastest normal paces, and the average pace of the Sessions
// between them. The zero value means too few timed Sessions to say.
type paceNorm struct {
	lower, upper, average float64
}

// known reports whether there were enough timed Sessions to say.
func (n paceNorm) known() bool { return n.upper > 0 }

// paceNorms are what's normal for the user in each kind.
type paceNorms [paceKinds]paceNorm

// newPaceNorms works out paceNorms from sessions, which should be all of the
// user's.
func newPaceNorms(sessions []statsSession) paceNorms {
	var points [paceKinds][]pacePoint
	for _, s := range sessions {
		sample, ok := sampleOf(s)
		if !ok || !sample.timed || sample.seconds <= 0 {
			continue
		}
		points[sample.kind] = append(points[sample.kind], pacePoint{
			logPace: math.Log(sample.covered / sample.seconds),
			seconds: sample.seconds,
			covered: sample.covered,
		})
	}
	var norms paceNorms
	for kind := range norms {
		norms[kind] = fenceNorm(points[kind])
	}
	return norms
}

// paceVerdict is what a Session's pace says of it.
type paceVerdict int

const (
	// paceUnjudged is for a Session with no time to trust, or of a kind with
	// too few timed Sessions to say what's normal. An untimed one isn't
	// judged because KOReader without the plugin times it from a pull Shisho
	// stamps to a push the device stamps, so a device clock running behind
	// could make real reading look like a skip.
	paceUnjudged paceVerdict = iota
	paceCounts
	// paceSkip is far faster than normal, or moved in no time at all.
	paceSkip
	// paceIdle is far slower than normal.
	paceIdle
)

// judge says whether sample counts toward pace.
func (n paceNorms) judge(sample paceSample) paceVerdict {
	norm := n[sample.kind]
	switch {
	case !norm.known() || !sample.timed:
		return paceUnjudged
	case sample.seconds == 0 || sample.covered/sample.seconds > norm.upper:
		return paceSkip
	case sample.covered/sample.seconds < norm.lower:
		return paceIdle
	}
	return paceCounts
}

// fenceNorm is Tukey's outer fences on points, one kind's Sessions, and the
// average pace of those inside them; zero with too few to judge.
func fenceNorm(points []pacePoint) paceNorm {
	if len(points) < minNormSessions {
		return paceNorm{}
	}
	slices.SortFunc(points, func(a, b pacePoint) int { return cmp.Compare(a.logPace, b.logPace) })
	lowerQuartile, upperQuartile := weightedQuantile(points, 0.25), weightedQuantile(points, 0.75)
	spread := max(upperQuartile-lowerQuartile, minLogSpread)
	lower, upper := lowerQuartile-fenceSpreads*spread, upperQuartile+fenceSpreads*spread
	var covered, seconds float64
	for _, p := range points {
		if p.logPace >= lower && p.logPace <= upper {
			covered += p.covered
			seconds += p.seconds
		}
	}
	return paceNorm{lower: math.Exp(lower), upper: math.Exp(upper), average: covered / seconds}
}

// paceTally sums the length covered in each kind and the time it took, over
// the Sessions that count toward pace.
type paceTally [paceKinds]struct {
	covered, seconds float64
}

// add adds share of sample, which counts.
func (t *paceTally) add(sample paceSample, share float64) {
	t[sample.kind].covered += sample.covered * share
	t[sample.kind].seconds += sample.seconds * share
}

// pace is the tally's pace in each kind it has any time in.
func (t *paceTally) pace() ReadingPace {
	rate := func(kind paceKind, per float64) *float64 {
		if t[kind].seconds == 0 {
			return nil
		}
		r := t[kind].covered / t[kind].seconds * per
		return &r
	}
	return ReadingPace{
		WordsPerMinute:    rate(paceWords, 60),
		ComicPagesPerHour: rate(paceComicPages, 3600),
		PDFPagesPerHour:   rate(pacePDFPages, 3600),
		ListeningSpeed:    rate(paceAudio, 1),
	}
}

// paceOf works out the range's pace and words read from sessions, judging
// each against what's normal for the user, and counting the share of each
// Session's time that falls in rng.
func paceOf(sessions []statsSession, norms paceNorms, rng dayRange, loc *time.Location) (ReadingPace, int) {
	var tally paceTally
	wordsRead := 0.0
	for _, s := range sessions {
		sample, ok := sampleOf(s)
		if !ok || !rng.mayTouchSession(s.StartedAt, s.EndedAt, s.Day) {
			continue
		}
		share := shareInRange(s, rng, loc)
		if share == 0 {
			continue
		}
		verdict := norms.judge(sample)
		if sample.kind == paceWords {
			credited := sample.covered
			if verdict == paceSkip {
				credited = sample.seconds * norms[paceWords].average
			}
			wordsRead += credited * share
		}
		if verdict == paceCounts {
			tally.add(sample, share)
		}
	}
	return tally.pace(), int(math.Round(wordsRead))
}

// userPaces are the paces of one user's Sessions and Read-throughs, by id,
// each only when it has one.
type userPaces struct {
	sessions     map[int]ReadingPace
	readThroughs map[int]ReadingPace
}

// session is the pace of the Session with id, or nil when it doesn't count.
func (p userPaces) session(id int) *ReadingPace { return paceIn(p.sessions, id) }

// readThrough is the pace of the Read-through with id, or nil when none of
// its Sessions count.
func (p userPaces) readThrough(id int) *ReadingPace { return paceIn(p.readThroughs, id) }

func paceIn(paces map[int]ReadingPace, id int) *ReadingPace {
	pace, ok := paces[id]
	if !ok {
		return nil
	}
	return &pace
}

// paces works out the pace of every Session and Read-through of userID's. It
// reads all their Sessions, as what's normal comes from all of them.
func (svc *Service) paces(ctx context.Context, userID int) (userPaces, error) {
	paces := userPaces{sessions: map[int]ReadingPace{}, readThroughs: map[int]ReadingPace{}}
	sessions, err := svc.statsSessions(ctx, userID, yearRange(nil))
	if err != nil {
		return paces, err
	}
	norms := newPaceNorms(sessions)
	tallies := map[int]*paceTally{}
	for _, s := range sessions {
		sample, ok := sampleOf(s)
		if !ok || norms.judge(sample) != paceCounts {
			continue
		}
		var own paceTally
		own.add(sample, 1)
		paces.sessions[s.ID] = own.pace()
		if s.ReadThroughID == nil {
			continue
		}
		tally := tallies[*s.ReadThroughID]
		if tally == nil {
			tally = &paceTally{}
			tallies[*s.ReadThroughID] = tally
		}
		tally.add(sample, 1)
	}
	for id, tally := range tallies {
		paces.readThroughs[id] = tally.pace()
	}
	return paces, nil
}

// ReadThroughPaces are the paces of userID's Read-throughs that have one, by
// id.
func (svc *Service) ReadThroughPaces(ctx context.Context, userID int) (map[int]ReadingPace, error) {
	paces, err := svc.paces(ctx, userID)
	return paces.readThroughs, err
}

// shareInRange is the fraction of s's time that falls on days in rng, as
// reading time is split across days.
func shareInRange(s statsSession, rng dayRange, loc *time.Location) float64 {
	parts := sessionParts(s.StartedAt, s.EndedAt, s.Duration, s.Day, loc)
	var in, total float64
	for _, part := range parts {
		total += part.Seconds
		if rng.contains(&part.Day) {
			in += part.Seconds
		}
	}
	if total == 0 {
		// No time to split: the Session counts where it ended.
		end := s.EndedAt.In(loc).Format(time.DateOnly)
		if s.Day != nil {
			end = *s.Day
		}
		if rng.contains(&end) {
			return 1
		}
		return 0
	}
	return in / total
}
