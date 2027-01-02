package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/salvage"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// AnalyzeScan configures Analyze. How much work is done (Effort, Budget) and
// which names are acceptable (Naming) are separate choices.
type AnalyzeScan struct {
	Profile Profile
	Effort  Effort // start from Profile.Effort
	Naming  Naming
	Limit   int // bytes in a name
	ASCII   bool
	Workers int

	Budget time.Duration // for the whole run, 0 for no limit
	Keep   int           // megabytes of memory to leave to other programs

	Vision vision.Config // the small picture model
	OCR    ocr.Config    // Command names the second program
	VLM    vlm.Config    // the vision-language model

	Require  []Part // refuse to start without these
	Without  []Part // do not use these, even if they are installed
	Journal  *vlm.Journal
	Plan     bool // stop after opening the files and estimate the rest
	Evidence bool // put the complete evidence into the report
	// Reuse opens only one of several files with equal content. The names are
	// the same without it.
	Reuse bool
	// Recover also reads single parts of files that are too damaged to be read
	// as a whole.
	Recover bool
	Tell    func(stage Stage, done, total int)
	// Careful says for each file that is not opened why, and leaves files alone
	// that are only in a cloud. Opening those would fetch them.
	Careful bool
	Count   func(Counts) // hears how the opening of files goes on
	Ready   func([]Part) // hears which optional parts will be used

	Free func(context.Context) resources.Free // replaces the measurement, for tests
}

// Analyze takes files through the stages that the profile allows, each only
// where the evidence so far calls for it, and proposes names. It writes
// nothing but the journal. The report is valid even with an error: a cancelled
// run returns what it has finished.
func Analyze(ctx context.Context, roots []string, c AnalyzeScan) (Analysis, error) {
	start := time.Now()
	if err := c.valid(); err != nil {
		return Analysis{}, err
	}
	p, err := newPipeline(ctx, roots, c.Workers, c.Tell)
	if err != nil {
		return Analysis{}, err
	}
	c.bound()
	parts := c.inspect(ctx)
	if err := require(parts, c.Require); err != nil {
		return Analysis{}, err
	}
	if c.Ready != nil {
		var use []Part
		for _, x := range parts {
			if x.State == stateReady {
				use = append(use, x.Part)
			}
		}
		c.Ready(use)
	}
	p.reuse, p.careful, p.count = c.Reuse, c.Careful, c.Count
	p.counts.Found = len(p.files)
	if p.count != nil {
		p.count(p.counts)
	}
	p.full, p.perFile, p.journal, p.tell = true, c.Effort.FileTime, c.Journal, c.Tell
	p.fuse = naming.FuseOptions{Goal: c.Naming.Goal, Limit: c.Limit, ASCII: c.ASCII, Mentions: vision.Mentions}
	p.missing = map[Stage]string{StageLabel: missing(parts, PartLabels), StageRead: missing(parts, PartOCR), StageDescribe: missing(parts, PartDescribe)}
	if ready(parts, PartLabels) {
		p.vision = &c.Vision
	}
	first := c.OCR
	switch second := ready(parts, PartSecond); {
	case ready(parts, PartOCR):
		first.Command = nil
		if p.ocr = &first; second {
			p.second = c.OCR.Command
		}
	case second: // the only reader there is, so it reads first
		p.ocr = &first
	}
	keep := c.Keep
	if keep == 0 {
		keep = 4096
	}
	c.VLM.Keep = keep
	// Labels and reading need a few hundred megabytes, so they may go on when
	// the large model may not. Its server checks the full margin itself.
	p.gate = &gate{floor: resources.Free{Memory: keep / 4, Commit: keep / 4, Disk: 512}, free: c.Free, wait: patience}
	if p.gate.free == nil {
		p.gate.free = func(ctx context.Context) resources.Free { return resources.Read(ctx, "") }
	} else {
		p.gate.wait = 0
	}
	if c.Budget > 0 {
		p.gate.until = start.Add(c.Budget)
	}

	out := Analysis{Schema: AnalysisSchema, Profile: c.Profile, Effort: c.Effort, Naming: c.Naming, BudgetMS: c.Budget.Milliseconds(), KeepMB: keep, Workers: c.Workers, Components: parts, Settings: map[string]string{}, Note: previewNote}
	if c.Reuse {
		out.Settings["copies"] = "opened once"
	}
	c.Limit = max(0, c.Limit)
	timed := func(s Stage, do func()) {
		begin := time.Now()
		do()
		p.wall[s] = time.Since(begin)
	}
	timed(StageOpen, func() { p.open(ctx) })
	if c.Recover && ctx.Err() == nil {
		out.Settings["recover"] = salvage.Version
		timed(StageRecover, func() { p.recover(ctx) })
	}
	if c.Plan {
		out.Estimate = p.estimate(c, parts)
		out.Millis = time.Since(start).Milliseconds()
		return out, ctx.Err()
	}
	broken := func(s Stage, part Part, err error, which []int) {
		if err == nil || ctx.Err() != nil {
			return
		}
		cause := CauseNone
		if errors.Is(err, vlm.ErrShort) {
			cause = CauseMemory
		}
		for _, i := range which {
			u := &p.files[i]
			if cause != CauseNone {
				u.limited(s, cause)
			} else {
				u.log(s, DidMiss, err.Error(), 0)
			}
			if s == StageLabel && u.Visual == nil {
				u.Visual = &evidence.Visual{Outcome: evidence.ReadSkipped, Reason: err.Error()}
			}
			if s == StageRead && u.Reading == nil {
				u.Reading = &evidence.Reading{Outcome: evidence.ReadSkipped, Reason: err.Error()}
			}
		}
		if cause != CauseNone {
			return
		}
		for i := range parts {
			if parts[i].Part == part {
				parts[i].State, parts[i].Detail = stateBroken, err.Error()
			}
		}
	}
	// A part that stops working costs its own evidence and nothing else.
	timed(StageLabel, func() { err = p.label(ctx) })
	if err != nil { // what is wanted takes long to find out
		broken(StageLabel, PartLabels, err, p.want(naming.StepLook))
	}
	timed(StageRead, func() { err = p.read(ctx) })
	if err != nil {
		broken(StageRead, PartOCR, err, p.want(naming.StepRead))
	}
	if c.Effort.Reread {
		timed(StageReread, func() { err = p.reread(ctx) })
		broken(StageReread, PartSecond, err, nil)
	}
	if c.Naming.Propose != ProposeSupported && c.Effort.Describe != reason.Never && c.Effort.Pictures > 0 && !slices.Contains(c.Without, PartDescribe) {
		timed(StageDescribe, func() { p.describe(ctx, c, &out, broken) })
	}
	p.share()
	p.every(func(i int) {
		u := &p.files[i]
		if !u.reached {
			cause := CauseTime
			if ctx.Err() != nil {
				cause = CauseCancelled
			}
			u.asked = ""
			u.limited(StageOpen, cause)
		} else {
			p.explain(u, c)
		}
		p.name(u)
	})
	for name, id := range map[string]string{"labels": p.labels, "read": p.reader, "readAgain": strings.Join(p.rereaders, " and ")} {
		if id != "" {
			out.Settings[name] = id
		}
	}
	out.PausedMS = p.gate.Paused.Milliseconds()
	out.collect(p, c)
	out.Millis = time.Since(start).Milliseconds()
	return out, ctx.Err()
}

// Valid checks the settings without starting anything.
func (c AnalyzeScan) Valid() error { return c.valid() }

func (c AnalyzeScan) valid() error {
	switch e := c.Effort; {
	case c.Profile == "":
		return errors.New("a profile is needed: fast, balanced or deep")
	case e.Pages < 1 || e.Pages > 12:
		return errors.New("pages must be 1-12")
	case e.Tries < 1 || e.FileTime <= 0 || e.FileTime > time.Hour:
		return errors.New("tries must be positive, and the time per file positive and at most an hour")
	case e.Pictures < 0 || c.Budget < 0 || c.VLM.KeepGPU < 0:
		return errors.New("limits must not be negative")
	case c.Keep != 0 && c.Keep < 512:
		return errors.New("at least 512 megabytes of memory must be left to other programs")
	case c.Profile == Fast && e.Describe != reason.Never:
		return errors.New("the profile fast uses no generative model")
	}
	return nil
}

// describe asks the vision-language model about pictures that the policy of
// the profile selects. It is told nothing about the names found so far.
func (p *pipeline) describe(ctx context.Context, c AnalyzeScan, out *Analysis, broken func(Stage, Part, error, []int)) {
	var which []int
	var files []evidence.FileEvidence
	for i := range p.files {
		u := &p.files[i]
		if !u.reached || !u.open || u.same != i || u.picture != nil && u.picture.Status != evidence.ImageDecoded && u.picture.Status != evidence.ImagePartial {
			continue
		}
		seen := naming.See(u.FileEvidence)
		if !seen.Picture {
			continue
		}
		wanted, why := c.Effort.Describe.Looks(seen, naming.Fuse(seen, p.fuse))
		if u.asked = why; !wanted {
			u.asked = ""
			u.log(StageDescribe, DidSkip, why, 0)
			continue
		}
		which, files = append(which, i), append(files, u.FileEvidence)
	}
	if len(which) == 0 {
		return
	}
	if why := p.missing[StageDescribe]; why != "" {
		for _, i := range which {
			p.files[i].log(StageDescribe, DidMiss, why, 0)
		}
		return
	}
	if p.shut(ctx, StageDescribe, which) != CauseNone {
		return
	}
	server, err := c.VLM.Prepare(ctx)
	if err != nil {
		if ctx.Err() != nil {
			p.shut(ctx, StageDescribe, which)
		}
		broken(StageDescribe, PartDescribe, err, which)
		return
	}
	defer server.Close()
	eyes := vlm.NewPreparer(server.Side())
	defer eyes.Close()
	journal := c.Journal
	if journal == nil { // still spares copies
		if journal, err = vlm.OpenJournal(""); err != nil {
			broken(StageDescribe, PartDescribe, err, which)
			return
		}
		defer journal.Close()
	}
	model := &vlm.Remembering{Model: server, Journal: journal, Settings: server.Settings()}
	out.Settings["describe"] = server.Settings()
	spent := map[string]time.Duration{}
	for _, i := range which {
		spent[p.files[i].Path] = p.files[i].spent
	}
	r, err := Escalate(ctx, files, EscalateScan{Policy: c.Effort.Describe, Goal: c.Naming.Goal, Look: &Looking{
		Model: model, Pictures: eyes, Limit: c.Effort.Pictures, Budget: p.gate.left(), Reused: func() int { return model.Reused },
		Load: func(ctx context.Context, q ai.Prompt) error {
			if model.Knows(q) {
				return nil
			}
			return server.Ready(ctx)
		},
		Each: func(path string) time.Duration { return max(time.Millisecond, p.perFile-spent[path]) },
		Tell: func(done, total int) {
			if p.tell != nil {
				p.tell(StageDescribe, done, total)
			}
		}}})
	st := server.Stats()
	out.Model = &st
	for n, i := range which {
		u := &p.files[i]
		if n >= len(r.Files) {
			u.limited(StageDescribe, CauseCancelled)
			continue
		}
		e := r.Files[n]
		took := time.Duration(e.Millis) * time.Millisecond
		switch {
		case e.Answer != nil && e.Answer.Name == "":
			u.log(StageDescribe, DidAbandon, "the model saw nothing it could name", took)
		case e.Answer != nil:
			u.answer = e.Answer
			did, why := DidRun, "the model named the picture"
			if e.Reused {
				did, why = DidReuse, "the answer was known from an earlier run or an identical picture"
			}
			u.log(StageDescribe, did, why, took)
		case e.late:
			u.limited(StageDescribe, CauseFileTime)
		case e.Problem == "not asked" && r.Cause != CauseNone:
			u.limited(StageDescribe, r.Cause)
		case e.Problem == "not asked":
			u.log(StageDescribe, DidMiss, strings.SplitN(r.Stopped, ";", 2)[0], 0)
		case strings.HasPrefix(e.Problem, vlm.ErrSkipped.Error()):
			u.log(StageDescribe, DidSkip, e.Problem, took)
		case e.Problem != "":
			u.log(StageDescribe, DidFail, e.Problem, took)
		case ctx.Err() != nil || err != nil:
			u.limited(StageDescribe, CauseCancelled)
		default:
			u.log(StageDescribe, DidSkip, e.Reason, took)
		}
	}
	if r.Stopped != "" && r.Cause == CauseNone {
		broken(StageDescribe, PartDescribe, errors.New(strings.SplitN(r.Stopped, ";", 2)[0]), nil)
	}
}

// explain adds the stages that apply to a file and were not needed, so that
// the report answers for every one of them.
func (p *pipeline) explain(u *unit, c AnalyzeScan) {
	if u.open && (u.picture == nil || u.picture.Status == evidence.ImageDecoded || u.picture.Status == evidence.ImagePartial) {
		seen := naming.See(u.FileEvidence)
		more := naming.Fuse(seen, p.fuse).More
		had := func(s Stage) bool { return slices.ContainsFunc(u.runs, func(r StageRun) bool { return r.Stage == s }) }
		u.asked = ""
		if seen.Picture && !had(StageLabel) {
			u.log(StageLabel, DidSkip, more.Reason, 0)
		}
		if (seen.Picture || strings.Contains(seen.Format, "pdf")) && !had(StageRead) {
			u.log(StageRead, DidSkip, more.Reason, 0)
		}
		if seen.Picture && !had(StageDescribe) {
			why := fmt.Sprintf("the profile %s uses no generative model", c.Profile)
			if c.Effort.Describe != reason.Never {
				why = "the naming policy or the limits allow no generated names"
			}
			u.log(StageDescribe, DidSkip, why, 0)
		}
	}
	order := []Stage{StageOpen, StageRecover, StageMeasure, StageLabel, StageRead, StageReread, StageDescribe}
	slices.SortStableFunc(u.runs, func(a, b StageRun) int { return slices.Index(order, a.Stage) - slices.Index(order, b.Stage) })
}

// notRead says why a file was not read completely although nothing is known to
// be wrong with it.
func notRead(u *unit) string {
	if a := u.picture; a != nil {
		switch a.Status {
		case evidence.ImageLimited:
			return "the picture is too large to decode safely"
		case evidence.ImageUnsupported:
			return "the picture was recognised, but there is no local decoder"
		}
	}
	if u.Observations != nil {
		return u.Observations.Limit
	}
	return ""
}

// damage says what is known to be missing from a file.
func damage(u *unit) string {
	if a := u.picture; a != nil {
		switch a.Status {
		case evidence.ImagePartial:
			return "part of the picture is missing"
		case evidence.ImageDamaged:
			return "nothing of the picture could be recovered"
		}
	}
	for _, n := range u.Name.Names {
		for _, c := range n.Conflicts {
			if strings.HasPrefix(c, "part of the file") {
				return c
			}
		}
	}
	return ""
}

func near(p *pipeline) [][]int {
	pictures := make([]*evidence.ImageAnalysis, len(p.files))
	for i := range p.files {
		if u := &p.files[i]; u.same == i {
			pictures[i] = u.picture
		}
	}
	return imaging.Alike(pictures)
}
