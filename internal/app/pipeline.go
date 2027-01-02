package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// Stage is one kind of work on a file, in the order in which a run does it.
type Stage string

const (
	StageList     Stage = "list"       // find the files; appears in progress only, without a total
	StageOpen     Stage = "open"       // format and stored content
	StageMeasure  Stage = "measure"    // decode a picture, assess damage, compare copies
	StageLabel    Stage = "label"      // the small picture model
	StageRead     Stage = "read"       // text recognition
	StageReread   Stage = "read-again" // one more reading, by other means
	StageDescribe Stage = "describe"   // the vision-language model
)

// Did is what became of a stage.
type Did string

const (
	DidRun     Did = "ran"
	DidRetry   Did = "retried"   // it ran, with more than one attempt
	DidReuse   Did = "reused"    // known from an identical file or an earlier run
	DidSkip    Did = "skipped"   // it could not have helped
	DidAbandon Did = "abandoned" // it ran and gave nothing usable
	DidFail    Did = "failed"
	DidMiss    Did = "unavailable" // wanted, but not installed or not working
	DidLimit   Did = "limited"     // wanted, but a limit came first
)

// StageRun records one stage of one file. It never quotes the file.
type StageRun struct {
	Stage  Stage  `json:"stage"`
	Did    Did    `json:"did"`
	For    string `json:"for,omitempty"`    // what called for it
	Why    string `json:"why"`              // what came of it
	Cause  Cause  `json:"cause,omitempty"`  // with "limited"
	Millis int64  `json:"millis,omitempty"` // with waiting for a shared model
}

// unit is one file on its way through the stages. Only one goroutine at a time
// works on it.
type unit struct {
	Suggestion
	open    bool // the file may be read again
	reached bool
	picture *evidence.ImageAnalysis
	same    int // the first file with the same content, or this one
	native  int // facts before recognition
	unread  int // facts before text recognition
	runs    []StageRun
	asked   string // why the next stage is wanted
	answer  *reason.Answer
	spent   time.Duration
	began   time.Time
}

func (u *unit) log(s Stage, d Did, why string, took time.Duration) {
	u.runs = append(u.runs, StageRun{Stage: s, Did: d, For: u.asked, Why: why, Millis: took.Milliseconds()})
}

func (u *unit) limited(s Stage, c Cause) {
	u.runs = append(u.runs, StageRun{Stage: s, Did: DidLimit, For: u.asked, Why: c.String(), Cause: c})
}

func (u *unit) has(s Stage, d Did) bool {
	return slices.ContainsFunc(u.runs, func(r StageRun) bool { return r.Stage == s && r.Did == d })
}

// pipeline holds what a run may use. Every command that names files from
// several kinds of evidence goes through it, so that they agree. The stages
// run one after another over the whole batch. Cheap evidence therefore comes
// first when time is short, and a model is released before the next is loaded.
type pipeline struct {
	vision  *vision.Config // off when nil
	ocr     *ocr.Config    // off when nil
	second  []string       // another recognition program, for reread only
	fuse    naming.FuseOptions
	always  bool // run every step that applies, whatever is known already
	workers int

	full    bool          // also hash files and measure pictures
	reuse   bool          // with full, open only the first of several copies
	perFile time.Duration // for all optional stages of a file together, 0 for no limit
	gate    *gate
	journal *vlm.Journal // keeps finished recognition, may be nil
	missing map[Stage]string
	tell    func(stage Stage, done, total int)
	// A stage may take several rounds, which are told as one.
	stage  Stage
	before int // files of earlier rounds
	expect int // files of all rounds, if that is known

	careful bool // see AnalyzeScan.Careful
	counts  Counts
	count   func(Counts) // may be nil
	counted sync.Mutex

	paths []string
	files []unit

	runtime, device, note string // of the small picture model
	batches               int
	wall                  map[Stage]time.Duration // of the whole batch
	labels                string                  // identity of that model
	reader                string                  // identity of the reader
	rereaders             []string
}

const (
	noVision = "picture recognition was not enabled for this run"
	noOCR    = "text recognition was not enabled for this run"
)

func newPipeline(ctx context.Context, roots []string, workers int, tell func(Stage, int, int)) (*pipeline, error) {
	if workers < 1 || workers > 32 {
		return nil, errors.New("workers must be 1-32")
	}
	var found func(int)
	if tell != nil {
		found = func(n int) { tell(StageList, n, 0) }
	}
	paths, err := inputs(ctx, roots, found)
	if err != nil {
		return nil, err
	}
	p := &pipeline{workers: min(workers, max(1, len(paths))), paths: paths, files: make([]unit, len(paths)), wall: map[Stage]time.Duration{}}
	for i := range p.files {
		p.files[i].same = i
		p.files[i].Path = paths[i]
	}
	return p, nil
}

// each hands files to the workers until a limit is reached, and returns the
// cause with the files that were not started.
func (p *pipeline) each(ctx context.Context, s Stage, which []int, heavy bool, worker func() (do func(int), done func())) (Cause, []int) {
	if len(which) == 0 {
		return CauseNone, nil
	}
	jobs := make(chan int)
	var finished atomic.Int64
	before := 0
	if s != "" { // work within a stage is not told
		if s != p.stage {
			p.stage, p.before = s, 0
		}
		before = p.before
		p.before += len(which)
	}
	total := max(before+len(which), p.expect)
	var wg sync.WaitGroup
	for range min(p.workers, len(which)) {
		wg.Go(func() {
			do, done := worker()
			defer done()
			for i := range jobs {
				do(i)
				if n := finished.Add(1); p.tell != nil && s != "" {
					p.tell(s, before+int(n), total)
				}
			}
		})
	}
	defer wg.Wait()
	defer close(jobs)
	for n, i := range which {
		if c := p.gate.enter(ctx, heavy); c != CauseNone {
			return c, which[n:]
		}
		jobs <- i
	}
	return CauseNone, nil
}

// timed runs one stage of a file within what is left of the file's own time.
// It reports whether that time ran out, which is not a failure of the file.
func (p *pipeline) timed(ctx context.Context, u *unit, do func(context.Context)) (took time.Duration, out bool) {
	begin := time.Now()
	if p.perFile <= 0 {
		do(ctx)
	} else {
		if u.spent >= p.perFile {
			return 0, true
		}
		limited, cancel := context.WithTimeout(ctx, p.perFile-u.spent)
		do(limited)
		out = limited.Err() != nil && ctx.Err() == nil
		cancel()
	}
	took = time.Since(begin)
	u.spent += took
	return took, out
}

// open reads what every file states. Nothing here is optional.
func (p *pipeline) open(ctx context.Context) Cause {
	all := make([]int, len(p.files))
	for i := range all {
		all[i] = i
	}
	hashes := make([]string, len(p.files))
	var known []twin
	pass := func(which []int) (Cause, []int) {
		return p.each(ctx, StageOpen, which, false, func() (func(int), func()) {
			native := tools.Parser{Flag: nativeFlag}
			analyst := imaging.NewAnalyst()
			return func(i int) {
					u := &p.files[i]
					defer p.tally(u)
					u.began = time.Now()
					if p.careful {
						if why := avoid(u.Path); why != "" {
							u.reached = true
							u.Metadata, u.Errors = map[string]string{}, []evidence.ToolError{{Source: evidence.SourceNativeMIME, Message: why}}
							u.runs = []StageRun{{Stage: StageOpen, Did: DidSkip, Why: why}}
							return
						}
					}
					var t *twin
					var first *unit
					if known != nil && known[i].hash != "" {
						if t = &known[i]; t.first != i {
							first = &p.files[t.first]
						}
					}
					if first != nil && t.unchanged(u.Path) && u.takeOver(first) {
						hashes[i] = u.SHA256
						return
					}
					u.FileEvidence, u.open = nativeEvidence(ctx, &native, p.paths[i])
					if ctx.Err() == nil && u.open && p.full {
						p.measure(ctx, u, analyst, t, first)
					}
					if ctx.Err() != nil {
						// Cut off half way: not the file's fault, and not a result.
						u.FileEvidence, u.open, u.picture, u.runs = baseEvidence(u.Path), false, nil, nil
						return
					}
					u.reached = true
					hashes[i] = u.SHA256 // empty in Suggest
					if u.runs = slices.Insert(u.runs, 0, StageRun{Stage: StageOpen, Did: DidRun, Why: "every file is read once", Millis: time.Since(u.began).Milliseconds()}); len(u.Errors) > 0 {
						u.runs[0].Did, u.runs[0].Why = DidFail, u.Errors[0].Message
					} else if o := u.Observations; o != nil && o.Limit != "" {
						u.runs[0].Why += ", " + o.Limit
						if o.Status == "limited" {
							u.runs[0].Did, u.runs[0].Why, u.runs[0].Cause = DidLimit, o.Limit, CauseSize
						}
					}
					u.native = len(u.Facts)
				}, func() {
					native.Close()
					analyst.Close()
				}
		})
	}
	var c Cause
	if p.reuse {
		known = p.twins(ctx)
		p.expect = len(p.files)
		defer func() { p.expect = 0 }()
		isCopy := func(i int) bool { return known[i].first != i }
		// Copies come last, when what they can take over is complete.
		own := slices.DeleteFunc(slices.Clone(all), isCopy)
		if c, _ = pass(own); c == CauseNone {
			c, _ = pass(slices.DeleteFunc(all, func(i int) bool { return !isCopy(i) }))
		}
	} else {
		c, _ = pass(all)
	}
	first := map[string]int{}
	for i, h := range hashes {
		if h == "" {
			continue
		}
		if at, ok := first[h]; ok {
			p.files[i].same = at
		} else {
			first[h] = i
		}
	}
	return c
}

// measure identifies the content and decodes a picture. A copy whose first
// file was decoded already, given as first, needs no second look.
func (p *pipeline) measure(ctx context.Context, u *unit, analyst *imaging.Analyst, t *twin, first *unit) {
	if t != nil && t.unchanged(u.Path) {
		u.SHA256 = t.hash
	} else {
		first = nil
		hash, err := utils.Digest(ctx, u.Path)
		if err != nil {
			u.Errors = append(u.Errors, evidence.ToolError{Source: evidence.SourceNativeMIME, Message: "the file changed or could not be read completely"})
			u.open = false
			return
		}
		u.SHA256 = hash
	}
	if !picture(u.DetectedMIME) {
		return
	}
	begin := time.Now()
	var a evidence.ImageAnalysis
	shared := first != nil && first.picture != nil
	if shared {
		a = *first.picture
	} else {
		var err error
		if a, err = analyst.Analyze(ctx, u.Path, 30*time.Second); err != nil || a.Status == evidence.ImageUnknown {
			return
		}
	}
	u.picture = &a
	u.Facts = addFacts(u.Facts, imaging.Facts(a))
	did, why := DidRun, "the picture was decoded"
	if shared {
		did, why = DidReuse, sharedContent
	}
	switch a.Status {
	case evidence.ImagePartial:
		if !shared {
			why = "part of the picture is missing"
		}
	case evidence.ImageDecoded:
	default:
		did, why = DidFail, map[evidence.ImageStatus]string{evidence.ImageUnsupported: "no local decoder for this format", evidence.ImageLimited: "the picture exceeds the decoding budget"}[a.Status]
		if why == "" {
			why = "the picture is damaged and nothing could be recovered"
		}
		// Every later stage decodes with the same code, so none can do better.
		u.Visual = &evidence.Visual{Outcome: evidence.ReadSkipped, Reason: why}
		u.Reading = &evidence.Reading{Outcome: evidence.ReadFailed, Reason: why}
	}
	u.log(StageMeasure, did, why, time.Since(begin))
}

// want lists the files whose evidence calls for a step. Copies wait for the
// first file with their content.
func (p *pipeline) want(s naming.Step) (which []int) {
	next := make([]naming.Request, len(p.files))
	p.every(func(i int) {
		if u := &p.files[i]; u.reached && u.open && u.same == i {
			next[i] = p.next(u)
		}
	})
	for i, n := range next {
		if n.Step == s {
			p.files[i].asked = n.Reason
			which = append(which, i)
		}
	}
	return which
}

// every calculates something for each file, several at a time. Nothing in it may
// look at another file, open one or wait.
func (p *pipeline) every(do func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(max(p.workers, 1), len(p.files)) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(p.files); i = int(next.Add(1)) - 1 {
				do(i)
			}
		})
	}
	wg.Wait()
}

// next is the step the current evidence calls for.
func (p *pipeline) next(u *unit) naming.Request {
	seen := naming.See(u.FileEvidence)
	if p.always && seen.Picture {
		if u.Visual == nil {
			return naming.Request{Step: naming.StepLook}
		}
		if u.Reading == nil {
			return naming.Request{Step: naming.StepRead}
		}
	}
	return naming.Fuse(seen, p.fuse).More
}

// shut reports that a limit forbids a stage before it has loaded anything, and
// records that for every file that wanted it.
func (p *pipeline) shut(ctx context.Context, s Stage, which []int) Cause {
	if p.gate == nil || len(which) == 0 {
		return CauseNone // Suggest finishes what it began
	}
	c := p.gate.enter(ctx, true)
	if c != CauseNone {
		for _, i := range which {
			p.files[i].limited(s, c)
		}
	}
	return c
}

// kept is recognition as the journal stores it.
type kept struct {
	Visual  *evidence.Visual  `json:"visual,omitempty"`
	Reading *evidence.Reading `json:"reading,omitempty"`
	Facts   []evidence.Fact   `json:"facts,omitempty"` // all that recognition has added so far
	Again   bool              `json:"again,omitempty"`
}

func (p *pipeline) recall(s Stage, identity string, u *unit, k *kept) bool {
	return p.journal != nil && u.SHA256 != "" && p.journal.Recall(string(s)+"|"+identity+"|"+u.SHA256, k)
}

func (p *pipeline) keep(s Stage, identity string, u *unit, k kept) {
	if p.journal != nil && u.SHA256 != "" {
		// A journal that cannot be written only costs a later run some time.
		_ = p.journal.Keep(string(s)+"|"+identity+"|"+u.SHA256, k)
	}
}

// label looks at pictures with the small model, in batches.
func (p *pipeline) label(ctx context.Context) error {
	which := p.want(naming.StepLook)
	skip := func(i int, why string) {
		p.files[i].Visual = &evidence.Visual{Outcome: evidence.ReadSkipped, Reason: why}
	}
	if p.vision == nil {
		for _, i := range which {
			skip(i, noVision)
			if why := p.missing[StageLabel]; why != "" {
				p.files[i].log(StageLabel, DidMiss, why, 0)
			}
		}
		return nil
	}
	p.labels = p.vision.Identity()
	which = slices.DeleteFunc(which, func(i int) bool {
		var k kept
		u := &p.files[i]
		if !p.recall(StageLabel, p.labels, u, &k) || k.Visual == nil {
			return false
		}
		u.Visual, u.Facts, u.Steps = k.Visual, addFacts(u.Facts[:u.native:u.native], k.Facts), append(u.Steps, naming.StepLook)
		u.log(StageLabel, DidReuse, "kept from an earlier run", 0)
		return true
	})
	if len(which) == 0 && p.journal != nil {
		return nil
	}
	if c := p.shut(ctx, StageLabel, which); c != CauseNone {
		for _, i := range which {
			skip(i, c.String())
		}
		return nil
	}
	model, err := p.vision.Open(ctx)
	if err != nil {
		return err
	}
	defer model.Close()
	// Pictures wait for the model without holding a decoder. This bounds them.
	pending := make(chan struct{}, 2*max(16, p.vision.Batch))
	var looking sync.WaitGroup
	cause, rest := p.each(ctx, StageLabel, which, true, func() (func(int), func()) {
		eyes := model.Reader()
		return func(i int) {
			u := &p.files[i]
			begin := time.Now()
			pic, ok := eyes.Prepare(ctx, u.Path)
			if !ok {
				skip(i, "not a picture this program can decode")
				u.log(StageLabel, DidSkip, u.Visual.Reason, time.Since(begin))
				return
			}
			pending <- struct{}{}
			looking.Go(func() {
				v := model.Recognise(ctx, pic)
				<-pending
				took := time.Since(begin) // mostly waiting for a batch, so not charged to the file
				u.Visual = &v
				u.Steps = append(u.Steps, naming.StepLook)
				if pic.Analysis != nil {
					u.Facts = addFacts(u.Facts, imaging.Facts(*pic.Analysis))
				}
				u.Facts = append(u.Facts, v.NamingFacts()...)
				if ctx.Err() != nil {
					u.limited(StageLabel, CauseCancelled)
					return
				}
				did, why := labelled(v)
				u.log(StageLabel, did, why, took)
				if did != DidFail {
					p.keep(StageLabel, p.labels, u, kept{Visual: u.Visual, Facts: u.Facts[u.native:]})
				}
			})
		}, eyes.Close
	})
	looking.Wait()
	for _, i := range rest {
		skip(i, cause.String())
		p.files[i].limited(StageLabel, cause)
	}
	p.runtime, p.device, p.note = model.Engine().Status()
	p.batches = model.Engine().Batches
	return nil
}

func labelled(v evidence.Visual) (Did, string) {
	switch v.Outcome {
	case evidence.ReadFailed:
		return DidFail, "the small picture model could not look: " + v.Reason
	case evidence.ReadSkipped:
		return DidSkip, v.Reason
	case evidence.ReadAbandoned:
		return DidAbandon, v.Reason
	}
	if v.Description == "" {
		return DidAbandon, "nothing in the picture was recognised with confidence"
	}
	return DidRun, "a cheap look tells what kind of picture it is"
}

func (p *pipeline) readers(ctx context.Context, c ocr.Config, n int) ([]*ocr.Reader, func(), error) {
	out := make([]*ocr.Reader, 0, n)
	done := func() {
		for _, r := range out {
			r.Close()
		}
	}
	for range n {
		r, err := c.Open(ctx)
		if err != nil {
			done()
			return nil, nil, err
		}
		out = append(out, r)
	}
	return out, done, nil
}

// read recognises text in the files where that could still improve the name.
func (p *pipeline) read(ctx context.Context) error {
	which := p.want(naming.StepRead)
	for _, i := range which {
		p.files[i].unread = len(p.files[i].Facts)
	}
	skip := func(i int, why string) {
		p.files[i].Reading = &evidence.Reading{Outcome: evidence.ReadSkipped, Reason: why}
	}
	if p.ocr == nil {
		for _, i := range which {
			skip(i, noOCR)
			if why := p.missing[StageRead]; why != "" {
				p.files[i].log(StageRead, DidMiss, why, 0)
			}
		}
		return nil
	}
	if len(which) == 0 && p.journal != nil {
		return nil
	}
	readers, done, err := p.readers(ctx, *p.ocr, min(p.workers, max(1, len(which))))
	if err != nil {
		return err
	}
	defer done()
	p.reader = p.ocr.Identity(readers[0])
	which = slices.DeleteFunc(which, func(i int) bool {
		var k kept
		u := &p.files[i]
		if !p.recall(StageRead, p.reader, u, &k) {
			return false
		}
		if k.Reading != nil {
			u.Reading, u.Facts, u.Steps = k.Reading, addFacts(u.Facts[:u.unread:u.unread], k.Facts), append(u.Steps, naming.StepRead)
		}
		u.log(StageRead, DidReuse, "kept from an earlier run", 0)
		return true
	})
	if c := p.shut(ctx, StageRead, which); c != CauseNone {
		for _, i := range which {
			skip(i, c.String())
		}
		return nil
	}
	var next atomic.Int64
	cause, rest := p.each(ctx, StageRead, which, true, func() (func(int), func()) {
		r := readers[next.Add(1)-1]
		return func(i int) {
			u := &p.files[i]
			took, late := p.timed(ctx, u, func(ctx context.Context) { readText(ctx, r, &u.FileEvidence) })
			if u.Reading == nil {
				if late {
					skip(i, CauseFileTime.String())
					u.limited(StageRead, CauseFileTime)
				} else {
					u.log(StageRead, DidSkip, "neither a picture nor a PDF", took)
				}
				return
			}
			u.Facts = addFacts(u.Facts[:u.unread:u.unread], u.Facts[u.unread:])
			u.Steps = append(u.Steps, naming.StepRead)
			if ctx.Err() != nil {
				u.limited(StageRead, CauseCancelled)
				return
			}
			did, why := wasRead(*u.Reading)
			if late { // what was read before that still counts
				u.limited(StageRead, CauseFileTime)
				return
			}
			u.log(StageRead, did, why, took)
			if did != DidFail {
				p.keep(StageRead, p.reader, u, kept{Reading: u.Reading, Facts: u.Facts[u.unread:]})
			}
		}, func() {}
	})
	for _, i := range rest {
		skip(i, cause.String())
		p.files[i].limited(StageRead, cause)
	}
	return nil
}

func wasRead(r evidence.Reading) (Did, string) {
	attempts := 0
	for _, s := range r.Steps {
		if s.Action == "retry" {
			attempts++
		}
	}
	switch {
	case r.Outcome == evidence.ReadSkipped:
		return DidSkip, r.Reason
	case r.Outcome == evidence.ReadFailed:
		return DidFail, r.Reason
	case r.Outcome == evidence.ReadAbandoned:
		return DidAbandon, r.Reason
	case attempts > 0:
		return DidRetry, r.Reason + ", after another attempt with other preparation"
	}
	return DidRun, r.Reason
}

// rereading is another way to read a file, chosen once.
type rereading struct{ config ocr.Config }

// reread gives difficult files one more reading by other means: a second
// engine where the first gave mostly unreliable words, or the first engine
// where screening saw no letters on what looks like a page. The better of the
// two readings stays.
func (p *pipeline) reread(ctx context.Context) error {
	if p.ocr == nil {
		return nil
	}
	plans := map[int]rereading{}
	var which []int
	for i := range p.files {
		u := &p.files[i]
		if !u.reached || !u.open || u.same != i || u.Reading == nil || u.has(StageRead, DidLimit) {
			continue
		}
		seen := naming.See(u.FileEvidence)
		if r := naming.Fuse(seen, p.fuse); r.Level >= naming.Descriptive && r.Names[0].Confidence != naming.Low {
			continue
		}
		reading, c := u.Reading, *p.ocr
		switch {
		case len(p.second) > 0 && !naming.Scene(seen) && (doubtful(*reading) || reading.Outcome == evidence.ReadAbandoned):
			// Words in a photo of a scene are scenery. A title is on the first
			// pages, and this engine needs many seconds for each.
			c.Pages = min(c.Pages, 2)
			c.Command, c.Policy.Alone = p.second, true
			plans[i], u.asked = rereading{c}, "the first reading was unreliable, and a second engine is installed"
		case reading.Outcome == evidence.ReadSkipped && u.has(StageRead, DidSkip) && naming.Page(seen):
			c.Policy.Always = true
			plans[i], u.asked = rereading{c}, "it looks like a page, although screening found no letters"
		default:
			continue
		}
		which = append(which, i)
	}
	var kinds [2][]int
	for _, i := range which {
		if plans[i].config.Policy.Alone {
			kinds[1] = append(kinds[1], i)
		} else {
			kinds[0] = append(kinds[0], i)
		}
	}
	for _, group := range kinds {
		if len(group) == 0 {
			continue
		}
		// The second engine is large, so only two copies of it run.
		n := min(p.workers, len(group))
		if plans[group[0]].config.Policy.Alone {
			n = min(n, 2)
		}
		if err := p.again(ctx, group, plans, n); err != nil {
			return err
		}
	}
	return nil
}

// doubtful reports that most words of a reading cannot be relied on.
func doubtful(r evidence.Reading) bool { return r.Words >= 5 && r.Trusted*3 < r.Words }

func (p *pipeline) again(ctx context.Context, which []int, plans map[int]rereading, n int) error {
	if p.shut(ctx, StageReread, which) != CauseNone {
		return nil
	}
	readers, done, err := p.readers(ctx, plans[which[0]].config, n)
	if err != nil {
		return err
	}
	defer done()
	identity := plans[which[0]].config.Identity(readers[0])
	p.rereaders = append(p.rereaders, identity)
	was := p.workers
	p.workers = n
	defer func() { p.workers = was }()
	var next atomic.Int64
	cause, rest := p.each(ctx, StageReread, which, true, func() (func(int), func()) {
		r := readers[next.Add(1)-1]
		return func(i int) {
			u := &p.files[i]
			var k kept
			if p.recall(StageReread, identity, u, &k) && k.Again {
				if k.Reading != nil {
					u.Reading, u.Facts = k.Reading, addFacts(u.Facts[:u.unread:u.unread], k.Facts)
				}
				u.log(StageReread, DidReuse, "kept from an earlier run", 0)
				return
			}
			other := u.FileEvidence
			other.Reading, other.Facts = nil, slices.Clone(u.Facts[:u.unread])
			took, late := p.timed(ctx, u, func(ctx context.Context) { readText(ctx, r, &other) })
			switch {
			case ctx.Err() != nil:
				u.limited(StageReread, CauseCancelled)
				return
			case late:
				u.limited(StageReread, CauseFileTime)
				return
			case other.Reading == nil || other.Reading.Outcome == evidence.ReadFailed:
				u.log(StageReread, DidFail, "the second attempt failed", took)
				return
			case other.Reading.Trusted <= u.Reading.Trusted || doubtful(*other.Reading):
				u.log(StageReread, DidAbandon, "it found no more reliable words", took)
				p.keep(StageReread, identity, u, kept{Again: true})
				return
			}
			u.Reading, u.Facts = other.Reading, addFacts(slices.Clone(other.Facts[:u.unread]), other.Facts[u.unread:])
			u.log(StageReread, DidRun, "it found more reliable words", took)
			p.keep(StageReread, identity, u, kept{Reading: u.Reading, Facts: u.Facts[u.unread:], Again: true})
		}, func() {}
	})
	for _, i := range rest {
		p.files[i].limited(StageReread, cause)
	}
	return nil
}

// sharedContent is why a copy needed no work of its own.
const sharedContent = "another file has the same content"

// share gives copies what was learned about the first file with their content.
func (p *pipeline) share() {
	for i := range p.files {
		u := &p.files[i]
		if u.same == i {
			continue
		}
		o := &p.files[u.same]
		if o.Visual != nil && u.Visual == nil {
			v := *o.Visual
			u.Visual = &v
		}
		if o.Recovered != nil && u.Recovered == nil {
			u.Recovered = o.Recovered
		}
		if o.Reading != nil && u.Reading == nil {
			r := *o.Reading
			u.Reading = &r
		}
		u.Facts = addFacts(u.Facts, o.Facts[o.native:])
		u.Steps = slices.Clone(o.Steps)
		u.answer = o.answer
		for _, r := range o.runs {
			switch {
			case r.Stage == StageOpen || r.Stage == StageMeasure:
			case r.Did == DidLimit || r.Did == DidMiss || r.Did == DidSkip || r.Did == DidFail:
				r.Millis = 0
				u.runs = append(u.runs, r)
			default:
				u.asked = r.For
				u.log(r.Stage, DidReuse, sharedContent, 0)
			}
		}
	}
}

// name fuses everything known about a file.
func (p *pipeline) name(u *unit) {
	seen := naming.See(u.FileEvidence)
	u.Name = naming.Fuse(seen, p.fuse)
	if u.Unresolved = naming.Escalate(seen, u.Name); u.Unresolved != nil {
		if v := u.Visual; v != nil && v.Reason == noVision {
			u.Unresolved.Missing = append(u.Unresolved.Missing, noVision)
		}
		if r := u.Reading; r != nil && r.Reason == noOCR {
			u.Unresolved.Missing = append(u.Unresolved.Missing, noOCR)
		}
	}
	for _, r := range u.runs {
		u.Millis += r.Millis
	}
}

// addFacts keeps the first of two equal facts. Two steps measure a picture.
func addFacts(have, more []evidence.Fact) []evidence.Fact {
	for _, x := range more {
		if !slices.Contains(have, x) {
			have = append(have, x)
		}
	}
	return have
}
