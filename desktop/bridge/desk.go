package bridge

//lint:file-ignore ST1005 a person reads these errors in the window

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Desk is the second bound service: choosing folders, starting an analysis,
// watching and stopping it, and finding earlier ones again. The work and its
// state belong to engine.Job. The page names nothing but numbers that it got
// from here, and paths come only from the dialogs of the system.
type Desk struct {
	review  *Review
	engine  *engine.Engine
	library engine.Library
	ask     Dialogs

	mu       sync.Mutex
	roots    []string
	parent   string // for new results; empty for the usual place
	counting *counting
	job      *running
	known    []string // folders with results; an entry is known by its place here
	numbers  int      // given to jobs and counts, never twice
	closing  time.Time
	polled   time.Time
	starting bool
	now      func() time.Time
	glance   func(dir string) engine.Glance

	shownRoots map[int][]string
	styling    sync.Mutex // one change of the interface settings at a time
}

// Dialogs ask a person for a folder. An empty answer means that they cancelled.
type Dialogs struct {
	Source, Place func() (string, error)
	Quit          func()
	// Demo is the folder of made-up files that came with the program, or empty.
	Demo string
	// Appearance hears of light, dark or system when a person changes it. May be
	// nil.
	Appearance func(string)
}

// running is the last analysis that this window started.
type running struct {
	id    int
	task  *engine.Job
	w     engine.Workspace
	roots []string
	conf  engine.Config
	can   []engine.Ability // as found at the start
}

func (r *running) active() bool { return r != nil && !r.task.Status().State.Final() }

type counting struct {
	id   int
	task engine.Task[engine.Survey]
}

func NewDesk(r *Review, e *engine.Engine, l engine.Library, ask Dialogs) *Desk {
	d := &Desk{review: r, engine: e, library: l, ask: ask, now: time.Now, glance: func(dir string) engine.Glance { return engine.At(dir).Glance() }}
	// A list that can't be written costs a shortcut, and no result.
	r.opened = func(dir string) { _ = l.Remember(engine.At(dir), d.now()) }
	return d
}

const mostRoots = 20

var (
	errBusy     = errors.New("An analysis is running. One runs at a time. Wait for it or stop it first.")
	errGone     = errors.New("This is not in the list any more.")
	errNoJob    = errors.New("There is no such analysis in this window.")
	errTrust    = errors.New("Contained mode covers previews only. Say that you trust these files to analyse them with ordinary readers.")
	errPlace    = errors.New("The results cannot be kept there. Choose another place for them.")
	errAmong    = errors.New("The results would be kept among the files to analyse, and a later analysis would read them. Choose another place for them.")
	errSettings = errors.New("These settings do not fit together.")
	errStart    = errors.New("The analysis could not be started. Check the folders and the place for the results.")
)

// ---- start

// Home is what the window shows first.
type Home struct {
	Recent []Recent
	Job    int // of this window, also when it has ended; 0 for none
	// Contained means that contained mode was asked for. It covers previews.
	Contained bool
	Usual     string // where results are kept unless a person chooses otherwise
	Settings  Settings
	Demo      bool // made-up files came with the program
	Interface Interface
}

// Recent is an earlier analysis.
type Recent struct {
	ID    int
	Title string
	Dir   string
	engine.Glance
	// Away means that the folder is on another computer. It is not looked at
	// before a person opens it.
	Away    bool
	CanOpen bool
	CanPart bool // the unfinished part can be looked at
	CanGoOn bool
	Here    bool // this window works on it
}

const glanceTime = 2 * time.Second

// Home lists what can be done and what was done. It opens no report.
func (d *Desk) Home() Home {
	visits := d.library.Recent()
	out := Home{Contained: engine.Containing(), Usual: d.library.Analyses(), Settings: usual(), Demo: d.demo() != "", Interface: d.Interface(), Recent: make([]Recent, len(visits))}
	d.mu.Lock()
	for i, v := range visits {
		out.Recent[i] = Recent{ID: d.number(v.Dir), Title: filepath.Base(v.Dir), Dir: v.Dir}
	}
	busy := ""
	if d.job != nil {
		out.Job = d.job.id
		if d.job.active() {
			busy = d.job.w.Dir
		}
	}
	d.mu.Unlock()
	// All are asked at once, so that a drive that sleeps keeps no other waiting.
	seen := make([]chan engine.Glance, len(out.Recent))
	for i, x := range out.Recent {
		seen[i] = make(chan engine.Glance, 1)
		go func() {
			if !engine.At(x.Dir).LocalRecord() {
				seen[i] <- engine.Glance{Problem: "Choose the results folder directly. Its location could not be verified as local and free of links."}
				return
			}
			seen[i] <- d.glance(x.Dir)
		}()
	}
	late, stop := context.WithTimeout(context.Background(), glanceTime)
	defer stop()
	for i := range out.Recent {
		x := &out.Recent[i]
		select {
		case x.Glance = <-seen[i]:
		case <-late.Done():
			select { // in time, and only looked at too late
			case x.Glance = <-seen[i]:
			default:
				x.Problem = "Its drive does not answer."
				continue
			}
		}
		x.Here = x.Dir == busy
		ended := x.State.Final() || x.State == ""
		x.CanOpen = x.Result
		x.CanPart = x.Part && ended
		x.CanGoOn = slices.Contains([]engine.State{engine.Interrupted, engine.Cancelled, engine.Failed}, x.State)
	}
	return out
}

// number gives a folder its number. The caller holds the lock.
func (d *Desk) number(dir string) int {
	i := slices.Index(d.known, dir)
	if i < 0 {
		i, d.known = len(d.known), append(d.known, dir)
	}
	return i + 1
}

func (d *Desk) knownFolder(id int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if id < 1 || id > len(d.known) {
		return "", errGone
	}
	return d.known[id-1], nil
}

func (d *Desk) folder(id int) (string, error) {
	dir, err := d.knownFolder(id)
	if err != nil {
		return "", err
	}
	if !engine.At(dir).LocalRecord() {
		return "", errors.New("Choose the results folder directly. Its location could not be verified as local and free of links.")
	}
	return dir, nil
}

// OpenKnown shows an earlier analysis, or the finished part of one that was
// stopped.
func (d *Desk) OpenKnown(id int, part bool) (*Summary, error) {
	dir, err := d.folder(id)
	if err != nil {
		return nil, err
	}
	return d.review.turnTo(dir, part)
}

// Forget takes an entry off the list. Its folder and all results stay.
func (d *Desk) Forget(id int) error {
	dir, err := d.knownFolder(id)
	if err != nil {
		return err
	}
	if d.library.Forget(dir) != nil {
		return errors.New("The list could not be changed.")
	}
	return nil
}

// ---- what to analyse

// Output is where the results will be kept.
type Output struct {
	Path    string
	Usual   bool
	Volume  utils.Volume
	Problem string
}

// Selection is what a person chose so far. Nothing of it was read.
type Selection struct {
	Roots []engine.Place
	Place Output
}

func (d *Desk) selection() Selection {
	d.mu.Lock()
	roots, parent := slices.Clone(d.roots), d.parent
	d.mu.Unlock()
	out := Selection{Roots: []engine.Place{}, Place: Output{Path: parent}}
	for _, r := range roots {
		out.Roots = append(out.Roots, engine.Look(r))
	}
	if parent == "" {
		out.Place.Path, out.Place.Usual = d.library.Analyses(), true
	} else if p := engine.Look(parent); p.Problem != "" {
		out.Place.Problem = p.Problem
	}
	out.Place.Volume = utils.VolumeOf(out.Place.Path)
	if engine.At(filepath.Join(out.Place.Path, "x")).Apart(roots) != nil {
		out.Place.Problem = errAmong.Error()
	}
	return out
}

// Selection returns what is chosen.
func (d *Desk) Selection() Selection { return d.selection() }

// ChooseSource asks for a folder and adds it, or takes it instead of the others.
// It reads nothing. Null means that the person cancelled.
func (d *Desk) ChooseSource(add bool) (*Selection, error) {
	return d.choose(d.ask.Source, func(dir string) error {
		if !add {
			d.roots = nil
		}
		if slices.Contains(d.roots, dir) {
			return nil
		}
		if len(d.roots) >= mostRoots {
			return fmt.Errorf("More than %d folders can't be analysed at once. Choose a folder that holds them.", mostRoots)
		}
		d.roots = append(d.roots, dir)
		return nil
	})
}

// demo returns the folder of made-up files if it is there, and no link.
func (d *Desk) demo() string {
	if d.ask.Demo == "" || !engine.RecordedLocal(d.ask.Demo) || engine.Look(d.ask.Demo).Problem != "" {
		return ""
	}
	return d.ask.Demo
}

// ChooseDemo takes the made-up files that came with the program instead of other
// folders. Everything after that is as with any folder: settings, check, start.
func (d *Desk) ChooseDemo() (*Selection, error) {
	return d.choose(func() (string, error) { return d.demo(), nil }, func(dir string) error { d.roots = []string{dir}; return nil })
}

// ChoosePlace asks where new results should be kept.
func (d *Desk) ChoosePlace() (*Selection, error) {
	return d.choose(d.ask.Place, func(dir string) error { d.parent = dir; return nil })
}

func (d *Desk) choose(ask func() (string, error), take func(string) error) (*Selection, error) {
	dir, err := ask()
	if err != nil {
		return nil, errors.New("Folder selection failed. Check permissions.")
	}
	if dir == "" {
		return nil, nil
	}
	dir = filepath.Clean(dir)
	d.mu.Lock()
	err = take(dir)
	d.mu.Unlock()
	if err != nil {
		return nil, err
	}
	d.stopCounting(0)
	s := d.selection()
	return &s, nil
}

// UsualPlace goes back to the usual place for results.
func (d *Desk) UsualPlace() Selection {
	d.mu.Lock()
	d.parent = ""
	d.mu.Unlock()
	return d.selection()
}

// Remove takes a folder off the selection, by its place in it. The path tells
// whether the page saw the same list.
func (d *Desk) Remove(place int, path string) Selection {
	d.mu.Lock()
	if place >= 0 && place < len(d.roots) && d.roots[place] == path {
		d.roots = slices.Delete(slices.Clone(d.roots), place, place+1)
	}
	d.mu.Unlock()
	d.stopCounting(0)
	return d.selection()
}

// ---- counting, which reads names and sizes only

// Counted is how far counting got.
type Counted struct {
	ID      int
	Running bool
	Seen    int // names so far
	Found   engine.Survey
	Whole   bool // Found covers everything
	Problem string
}

// Count begins to count the files of the selection. An earlier count stops.
func (d *Desk) Count() (Counted, error) {
	d.stopCounting(0)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.starting || d.job.active() {
		return Counted{}, errBusy
	}
	t, err := d.engine.Survey(context.Background(), d.roots)
	if err != nil {
		return Counted{}, errors.New("The files can't be counted, as a folder can't be reached.")
	}
	d.numbers++
	d.counting = &counting{d.numbers, t}
	return Counted{ID: d.numbers, Running: true}, nil
}

// Counting returns the state of a count.
func (d *Desk) Counting(id int) (Counted, error) {
	d.mu.Lock()
	c := d.counting
	d.mu.Unlock()
	if c == nil || c.id != id {
		return Counted{}, errStopped
	}
	return c.look(), nil
}

func (c *counting) look() Counted {
	s := c.task.Status()
	out := Counted{ID: c.id, Running: !s.State.Final(), Seen: s.Done}
	if !out.Running {
		found, err := c.task.Result()
		out.Found, out.Whole = found, err == nil
		switch {
		case errors.Is(err, engine.ErrCancelled):
			out.Problem = "Counting was stopped. The analysis itself doesn't need it."
		case err != nil:
			out.Problem = "A folder can't be read."
		}
	}
	return out
}

// StopCounting ends a count.
func (d *Desk) StopCounting(id int) { d.stopCounting(id) }

func (d *Desk) stopCounting(id int) {
	d.mu.Lock()
	c := d.counting
	d.mu.Unlock()
	if c != nil && (id == 0 || c.id == id) {
		c.task.Cancel()
	}
}

// ---- settings

// Settings are the choices that the page offers. Everything else keeps the
// value of engine.Defaults.
type Settings struct {
	Depth        app.Profile // fast, balanced or deep
	OCR          bool
	Languages    string // of text recognition, such as eng+fra
	Labels       bool
	Describe     bool // needs more than fast
	GPU          bool // for Describe
	Pictures     bool
	Recover      bool
	Workers      int
	MemoryMB     int
	KeepFreeMB   int
	Minutes      int // for the whole analysis, 0 for no limit
	PlainNames   bool
	Transactions bool
	Identifying  bool
}

// usual settings are those of the engine, with everything off that starts a
// program or a model of somebody else, or searches damaged files. None of these
// readers is contained, so a person turns them on.
func usual() Settings {
	c := engine.Defaults()
	return Settings{Depth: c.Preferences.Profile, Pictures: c.Job.ComparePictures, Workers: c.Preferences.Workers, MemoryMB: c.Job.Memory, KeepFreeMB: c.Preferences.KeepFree}
}

var languages = regexp.MustCompile(`^[A-Za-z_]{2,20}(\+[A-Za-z_]{2,20}){0,9}$`)

func (s Settings) config() (engine.Config, error) {
	c := engine.Defaults()
	if s.Minutes < 0 || s.Minutes > 7*24*60 || s.Languages != "" && !languages.MatchString(s.Languages) {
		return c, errSettings
	}
	p, j := &c.Preferences, &c.Job
	p.Profile, p.Languages, p.Workers, p.KeepFree, p.ASCII = s.Depth, s.Languages, s.Workers, s.KeepFreeMB, s.PlainNames
	if s.GPU {
		p.Device = "gpu"
	}
	if !s.OCR {
		p.Without = append(p.Without, app.PartOCR, app.PartPages)
	}
	if !s.Labels {
		p.Without = append(p.Without, app.PartLabels)
	}
	if !s.Describe {
		p.Without = append(p.Without, app.PartDescribe)
	}
	j.ComparePictures, j.RecoverDamaged, j.Memory, j.Budget, j.Careful = s.Pictures, s.Recover, s.MemoryMB, time.Duration(s.Minutes)*time.Minute, true
	c.Experiments = engine.Experiments{Transactions: s.Transactions, Identifying: s.Identifying}
	return c, nil
}

// wrong turns an error of the settings into words that name no path.
func wrong(err error) error {
	var s engine.SettingError
	if errors.As(err, &s) && s.Setting != "workspace" {
		return fmt.Errorf("The setting %s %s.", s.Setting, s.Why)
	}
	return errSettings
}

// Abilities says what an analysis with these settings does and what is missing
// on this computer.
func (d *Desk) Abilities(s Settings) ([]engine.Ability, error) {
	c, err := s.config()
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	out, err := d.engine.Abilities(ctx, c)
	if err != nil {
		return nil, wrong(err)
	}
	return out, nil
}

// ---- before the start

// Preflight sums up what would happen.
type Preflight struct {
	Selection
	Abilities []engine.Ability
	Readers   []engine.Reader
	Contained bool // contained mode was asked for, which an analysis can't offer

	Counted      *Counted
	FreeDiskMB   int // -1 if unknown
	NeededMB     int // for the results, roughly; -1 if the files were not counted
	FreeMemoryMB int
	WorkersMB    int // roughly, for all workers together

	Problems []string // while there are any, nothing starts
	Notes    []string
}

// Measured with made-up files, see docs/m8b3.md: twice what a scan wrote for
// each file, and the memory of the readers for each file that is open at once.
const (
	resultKB = 12
	workerMB = 200
)

// Check looks at everything that can be known before the start. It opens no
// file of the selection.
func (d *Desk) Check(s Settings) (Preflight, error) {
	out := Preflight{Selection: d.selection(), Contained: engine.Containing(), NeededMB: -1, WorkersMB: workerMB * max(s.Workers, 1)}
	c, err := s.config()
	if err != nil {
		return out, err
	}
	if out.Abilities, err = d.Abilities(s); err != nil {
		return out, err
	}
	out.Readers = engine.Readers(c)
	d.mu.Lock()
	if d.counting != nil {
		x := d.counting.look()
		out.Counted = &x
	}
	busy := d.starting || d.job.active()
	d.mu.Unlock()
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	free := engine.Room(ctx, out.Place.Path)
	out.FreeDiskMB, out.FreeMemoryMB = free.Disk, free.Memory

	no := func(why string) { out.Problems = append(out.Problems, why) }
	note := func(what string) { out.Notes = append(out.Notes, what) }
	if busy {
		no(errBusy.Error())
	}
	if len(out.Roots) == 0 {
		no("No folder is chosen.")
	}
	for _, r := range out.Roots {
		if r.Problem != "" {
			no(filepath.Base(r.Path) + ": " + r.Problem)
		}
		switch r.Volume {
		case utils.VolumeNetwork:
			note(filepath.Base(r.Path) + " is on another computer. All its files are read over the network, and there are no previews of them if its path begins with two backslashes.")
		case utils.VolumeRemovable:
			note(filepath.Base(r.Path) + " is on a removable drive. Keep it connected until the analysis has ended. Contained previews can't be made from it.")
		}
	}
	if out.Place.Problem != "" {
		no(out.Place.Problem)
	}
	if !out.Place.Usual {
		note("The results hold names, paths and texts of your files. In a place of your own choice, other people who use this computer or drive may be able to read them.")
	}
	if x := out.Counted; x != nil && x.Whole {
		f := x.Found
		out.NeededMB = f.Files*resultKB>>10 + 10
		if f.Files == 0 {
			no("There is no file to analyse in the chosen folder.")
		}
		if f.Reviews > 0 {
			note(fmt.Sprintf("%d earlier analyses lie among these files. Their reports would be analysed like other files.", f.Reviews))
		}
		if out.FreeDiskMB >= 0 && out.FreeDiskMB < out.NeededMB {
			no("There is too little free space for the results.")
		}
	}
	return out, nil
}

// Begin starts an analysis of the selection in a new folder. In contained mode
// it needs a word of the person, as its readers have all rights of the user.
func (d *Desk) Begin(s Settings, trusted bool) (Progress, error) {
	c, err := s.config()
	if err != nil {
		return Progress{}, err
	}
	if engine.Containing() && !trusted {
		return Progress{}, errTrust
	}
	chosen := d.selection()
	if len(chosen.Roots) == 0 || chosen.Place.Problem != "" || slices.ContainsFunc(chosen.Roots, func(p engine.Place) bool { return p.Problem != "" }) {
		return Progress{}, errStart
	}
	roots := make([]string, len(chosen.Roots))
	for i, r := range chosen.Roots {
		roots[i] = r.Path
	}
	if _, err := d.engine.Analysis(c); err != nil {
		return Progress{}, wrong(err)
	}
	return d.launch(func() (engine.Request, error) {
		w, err := engine.Reserve(chosen.Place.Path, roots, d.now())
		if err != nil {
			return engine.Request{}, errPlace
		}
		return engine.Request{Workspace: w, Roots: roots, Config: c}, nil
	})
}

// launch starts one analysis and no second one beside it.
func (d *Desk) launch(prepare func() (engine.Request, error)) (Progress, error) {
	d.mu.Lock()
	if d.starting || d.job.active() {
		d.mu.Unlock()
		return Progress{}, errBusy
	}
	d.starting = true
	c := d.counting
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.starting = false
		d.mu.Unlock()
	}()
	if c != nil { // it would hold the turn of the engine
		c.task.Cancel()
		<-c.task.Done()
	}
	q, err := prepare()
	if err != nil {
		return Progress{}, err
	}
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	can, _ := d.engine.Abilities(ctx, q.Config)
	stop()
	t, err := d.engine.Scan(context.Background(), q)
	if err != nil {
		q.Workspace.Abandon() // only an empty folder goes
		switch {
		case errors.Is(err, engine.ErrBusy):
			return Progress{}, errors.New("Another window is working on this analysis.")
		case errors.As(err, new(engine.SettingError)):
			return Progress{}, wrong(err)
		}
		return Progress{}, errStart
	}
	_ = d.library.Remember(q.Workspace, d.now())
	d.mu.Lock()
	d.numbers++
	j := &running{d.numbers, t.Job, q.Workspace, q.Roots, q.Config, can}
	d.job, d.closing = j, time.Time{}
	d.mu.Unlock()
	return d.Progress(j.id)
}

// ---- going on

// GoingOn is what going on with an earlier analysis means.
type GoingOn struct {
	ID int
	engine.Resumption
	Title     string
	Dir       string // where its results are, and will be
	State     engine.State
	Contained bool
	Abilities []engine.Ability
	Readers   []engine.Reader
}

// LookAtKnown says whether an earlier analysis can go on. It changes nothing.
func (d *Desk) LookAtKnown(id int) (GoingOn, error) {
	dir, err := d.folder(id)
	if err != nil {
		return GoingOn{}, err
	}
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	w := engine.At(dir)
	r, err := d.engine.Resumption(ctx, w)
	if err != nil {
		return GoingOn{}, errors.New("The record of this analysis can't be read. Start a new one.")
	}
	out := GoingOn{ID: id, Resumption: r, Title: filepath.Base(dir), Dir: dir, State: w.Glance().State, Contained: engine.Containing(), Readers: engine.Readers(r.Config)}
	if len(r.Far) > 0 {
		out.Problem = "A recorded folder may be remote or linked. Select the source folders yourself for a new analysis."
	}
	if out.Problem == "" {
		out.Abilities, _ = d.engine.Abilities(ctx, r.Config)
	}
	d.mu.Lock()
	if d.shownRoots == nil {
		d.shownRoots = make(map[int][]string)
	}
	d.shownRoots[id] = slices.Clone(r.Roots)
	d.mu.Unlock()
	return out, nil
}

// SameFolders takes the folders of an earlier analysis for a new one.
func (d *Desk) SameFolders(id int) (*Selection, error) {
	dir, err := d.folder(id)
	if err != nil {
		return nil, err
	}
	g := engine.At(dir).Glance()
	if len(g.Roots) == 0 {
		return nil, errors.New("The record of this analysis names no folders. Choose them yourself.")
	}
	// The record may come from somebody else. A folder on another computer is
	// asked for only if a person chooses it, see engine.Resumption.
	roots := slices.Clone(g.Roots)
	if slices.ContainsFunc(roots, func(root string) bool { return !engine.RecordedLocal(root) }) {
		return nil, errors.New("Choose the source folders yourself. A recorded location may be remote or linked.")
	}
	d.mu.Lock()
	d.roots = roots[:min(len(roots), mostRoots)]
	d.mu.Unlock()
	d.stopCounting(0)
	s := d.selection()
	return &s, nil
}

// GoOn starts an earlier analysis again, with its own folders and settings.
func (d *Desk) GoOn(id int, trusted bool) (Progress, error) {
	dir, err := d.folder(id)
	if err != nil {
		return Progress{}, err
	}
	if engine.Containing() && !trusted {
		return Progress{}, errTrust
	}
	return d.launch(func() (engine.Request, error) {
		ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		r, err := d.engine.Resumption(ctx, engine.At(dir))
		if err != nil {
			return engine.Request{}, errors.New("The record of this analysis can't be read. Start a new one.")
		}
		if r.Problem != "" {
			return engine.Request{}, errors.New(r.Problem)
		}
		d.mu.Lock()
		shown := d.shownRoots[id]
		d.mu.Unlock()
		if !slices.Equal(shown, r.Roots) || len(r.Far) > 0 {
			return engine.Request{}, errors.New("The folders changed or could be remote or linked. Choose the folders yourself for a new analysis.")
		}
		for _, root := range r.Roots {
			if p := engine.Look(root); p.Problem != "" {
				return engine.Request{}, errors.New(p.Problem)
			}
		}
		if l := r.Config.Preferences.Languages; l != "" && !languages.MatchString(l) {
			return engine.Request{}, errSettings
		}
		r.Config.Job.Careful = true // also for what the command line began
		return engine.Request{Workspace: engine.At(dir), Roots: r.Roots, Config: r.Config, Replace: r.Replaces}, nil
	})
}
