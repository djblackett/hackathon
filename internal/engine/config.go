package engine

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/doctext"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// Config is everything a person can choose for a scan. What a computer can do
// is in Device and Engine.Parts, where models lie is in Models, and what nobody
// can choose is in Limits. No field turns on a network, a service or an action
// on files, because none exists here.
type Config struct {
	Preferences Preferences `json:"preferences"`
	Job         JobSettings `json:"job"`
	Experiments Experiments `json:"experiments"`
}

// Preferences are lasting wishes, which a program may keep.
type Preferences struct {
	Profile    app.Profile `json:"profile"`
	Goal       naming.Goal `json:"goal"`
	Propose    app.Propose `json:"propose"`
	Categories bool        `json:"categories"` // allow broad names such as "castle"
	NameBytes  int         `json:"nameBytes"`
	ASCII      bool        `json:"ascii"`
	Languages  string      `json:"languages,omitempty"` // of text recognition, such as eng+fra
	Device     string      `json:"device"`              // cpu or gpu, for the vision-language model
	Workers    int         `json:"workers"`
	KeepFree   int         `json:"keepFreeMb"`
	KeepGPU    int         `json:"keepGpuFreeMb,omitempty"`
	Without    []app.Part  `json:"without,omitempty"` // parts to leave alone, even if they are installed
}

// JobSettings are about one scan. A nil pointer means the value of the profile.
type JobSettings struct {
	Budget   time.Duration  `json:"budgetNs,omitempty"` // 0 for no limit
	FileTime *time.Duration `json:"fileTimeNs,omitempty"`
	Pages    *int           `json:"pages,omitempty"`
	Tries    *int           `json:"tries,omitempty"`
	Pictures *int           `json:"pictures,omitempty"` // to describe at most
	Require  []app.Part     `json:"require,omitempty"`

	RecoverDamaged bool `json:"recoverDamaged"` // read single parts of damaged files
	// ComparePictures decodes every picture, which takes the most time.
	ComparePictures bool `json:"comparePictures"`
	Memory          int  `json:"memoryMb"` // for what is kept of files to compare them
	// Careful leaves files alone that are only in a cloud, as opening them would
	// fetch them, and says for every file that is not opened why.
	Careful bool `json:"careful,omitempty"`
}

// Experiments are not good enough to be on by default.
type Experiments struct {
	Transactions bool `json:"transactions"` // tested on made-up papers only
	Identifying  bool `json:"identifying"`  // titles that may name a person
}

// Defaults are those of the command line.
func Defaults() Config {
	return Config{
		Preferences: Preferences{Profile: app.Fast, Goal: naming.GoalRecovery, Propose: app.ProposeGuesses, Categories: true, NameBytes: 80, Device: "cpu", Workers: 4, KeepFree: 4096},
		Job:         JobSettings{ComparePictures: true, Memory: app.DefaultMemory},
	}
}

// Models says where optional programs and models lie. An empty value means the
// usual place. Nothing is started before a scan needs it.
type Models struct {
	Vision string // folder of the small picture model
	VLM    string // folder of the vision-language model
	OCR    string // command of a second recognition program, for the profile deep

	visionCommand, vlmCommand []string
	free                      func(context.Context) resources.Free
}

// Substitute replaces the models and the measurement of memory. It is for
// tests.
func (m Models) Substitute(vision, describe []string, free func(context.Context) resources.Free) Models {
	m.visionCommand, m.vlmCommand, m.free = vision, describe, free
	return m
}

// SettingError names the setting that is wrong, so that a program can point at
// its own flag or field.
type SettingError struct{ Setting, Why string }

func (e SettingError) Error() string { return e.Setting + " " + e.Why }

// Limit is a boundary that no setting moves.
type Limit struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Why   string `json:"why"`
}

// Limits lists the boundaries that a person may want to know.
func Limits() []Limit {
	return []Limit{
		{"network", "none", "files, text and names never leave the computer"},
		{"sources", "read only", "no function of this program renames, moves or deletes them"},
		{"parser memory", "384 MB", "a parser that needs more is stopped, and the file counts as not read"},
		{"inner file of a document", "2 MB of 12 MB in all", "the rest is left out and said so; it is no sign of damage"},
		{"workers", "1 to 32", "each can hold a parser"},
		{"name", "1 to 80 bytes", "longer names fail on some systems"},
		{"parts listed for one damaged file", "10000", "more are counted only"},
	}
}

// Analysis turns a configuration into the settings of the first step. It
// checks everything that can be checked without files.
func (e *Engine) Analysis(c Config) (app.AnalyzeScan, error) {
	p, j := c.Preferences, c.Job
	s := app.AnalyzeScan{Profile: p.Profile, Limit: p.NameBytes, ASCII: p.ASCII, Workers: p.Workers, Budget: j.Budget, Keep: p.KeepFree, Require: j.Require, Recover: j.RecoverDamaged, Careful: j.Careful, Without: p.Without, Free: e.models.free}
	var err error
	if s.Effort, err = p.Profile.Effort(); err != nil {
		return s, err
	}
	if s.Naming.Goal, err = naming.ParseGoal(string(p.Goal)); err != nil {
		return s, err
	}
	if s.Naming.Propose, err = app.ParsePropose(string(p.Propose)); err != nil {
		return s, err
	}
	s.Naming.Categories = p.Categories
	generates := s.Effort.Describe != reason.Never
	useless := "has no use with the profile " + string(p.Profile) + ", which describes no pictures"
	switch {
	case p.NameBytes < 1 || p.NameBytes > 80:
		return s, SettingError{"nameBytes", "must be 1-80"}
	case p.Workers < 1 || p.Workers > 32:
		return s, SettingError{"workers", "must be 1-32"}
	case p.Device != "cpu" && p.Device != "gpu":
		return s, SettingError{"device", "must be cpu or gpu"}
	case p.KeepFree < 512:
		return s, SettingError{"keepFree", "must be at least 512"}
	case p.KeepGPU < 0:
		return s, SettingError{"keepGpuFree", "must not be negative"}
	case j.Budget < 0:
		return s, SettingError{"budget", "must not be negative"}
	case j.Pictures != nil && !generates:
		return s, SettingError{"pictures", useless}
	case e.models.OCR != "" && !s.Effort.Reread:
		return s, SettingError{"ocrCommand", "requires the profile deep"}
	}
	for _, part := range j.Require {
		if !slices.Contains(app.Parts, part) {
			return s, SettingError{"require", fmt.Sprintf("knows no part %q; there are %v", part, app.Parts)}
		}
	}
	for _, part := range p.Without {
		if !slices.Contains(app.Parts, part) {
			return s, SettingError{"without", fmt.Sprintf("knows no part %q; there are %v", part, app.Parts)}
		}
		if slices.Contains(j.Require, part) {
			return s, SettingError{"without", fmt.Sprintf("leaves out the part %s, which is required", part)}
		}
	}
	if j.FileTime != nil {
		s.Effort.FileTime = *j.FileTime
	}
	if j.Pages != nil {
		s.Effort.Pages = *j.Pages
	}
	if j.Tries != nil {
		s.Effort.Tries = *j.Tries
	}
	if j.Pictures != nil {
		s.Effort.Pictures = *j.Pictures
	}
	s.Vision = vision.Config{Dir: e.models.Vision, Timeout: time.Minute, Command: e.models.visionCommand}
	s.OCR = ocr.Config{Languages: p.Languages, Command: ocr.SplitCommand(e.models.OCR)}
	s.VLM = vlm.Config{Dir: e.models.VLM, Device: p.Device, KeepGPU: p.KeepGPU, Command: e.models.vlmCommand, Free: e.models.free}
	return s, s.Valid()
}

// relations are the settings of the second step, which always compares all
// that can be compared.
func (c Config) relations(names string) (app.RelateScan, error) {
	memory := c.Job.Memory
	if memory == 0 {
		memory = app.DefaultMemory
	}
	if memory < 64 || memory > 65536 {
		return app.RelateScan{}, SettingError{"memory", "must be 64-65536"}
	}
	return app.RelateScan{Reports: []string{names}, Inspect: true, Damaged: true, Text: true, Versions: true, References: true, Stated: true,
		Pictures: c.Job.ComparePictures, Crops: c.Job.ComparePictures, Limits: parts.Defaults, TextLimits: doctext.Defaults,
		Workers: c.Preferences.Workers, Budget: c.Job.Budget, Memory: memory}, nil
}

func (c Config) collections() collect.Options {
	return collect.Options{Transactions: c.Experiments.Transactions, Identifying: c.Experiments.Identifying, ASCII: c.Preferences.ASCII}
}
