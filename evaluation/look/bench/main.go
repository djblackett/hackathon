// Command bench shows the pictures of an evaluation file to a local model
// through the shipped worker, questions and checks. Evaluation only.
//
//	bench -dir .m3-vlm/models -model qwen3.5-4b -configs generate:nothing -name held < cases.json
//
// Answers go to a journal first. Running the same command again asks only what
// is missing. The result file appears, whole, when nothing is missing any more.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

type file struct {
	ID       string                `json:"id"`
	Evidence evidence.FileEvidence `json:"evidence"`
	Source   string                `json:"source"`
}

type answer struct {
	ID      string        `json:"id"`
	Config  string        `json:"config"`
	Asked   bool          `json:"asked"`
	Current string        `json:"current"`
	Case    reason.Case   `json:"case"`
	Level   int           `json:"level"`
	Policy  []string      `json:"policies"` // those that would ask
	Answer  reason.Answer `json:"answer"`
	Problem string        `json:"problem,omitempty"`
	Raw     string        `json:"raw,omitempty"`
	In      int           `json:"in"`
	Out     int           `json:"out"`
	ReadMS  int64         `json:"readMs"` // picture and prompt
	WriteMS int64         `json:"writeMs"`
	WallMS  int64         `json:"wallMs"`
	PrepMS  float64       `json:"prepMs"`
	Reused  bool          `json:"reused"`
}

func main() {
	vlm.WorkerMain()
	c := vlm.Config{Evaluation: true}
	flag.StringVar(&c.Dir, "dir", ".m3-vlm/models", "folder with the runtime and the models")
	flag.StringVar(&c.Model, "model", "", "model")
	flag.StringVar(&c.Device, "device", "gpu", "gpu or cpu")
	flag.IntVar(&c.Side, "side", 0, "longest side of the pictures")
	flag.IntVar(&c.Tokens, "tokens", 0, "least number of tokens per picture")
	flag.IntVar(&c.Layers, "layers", 0, "layers on the graphics card")
	flag.IntVar(&c.Threads, "threads", 0, "processor threads")
	flag.IntVar(&c.Recycle, "recycle", 0, "requests before the server is replaced")
	configs := flag.String("configs", "generate:nothing", "task:hint, separated by commas; m5a is the frozen question")
	name := flag.String("name", "", "name of the run")
	out := flag.String("out", ".m3-vlm/runs", "folder for journals and results")
	limit := flag.Int("limit", 0, "first files only")
	repeat := flag.Int("repeat", 1, "ask everything this often, without the journal, to watch memory")
	count := flag.Bool("count", false, "only count what each policy would ask about, without a model")
	flag.Parse()
	if *count {
		if err := counts(); err != nil {
			log.Fatal(err)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, c, strings.Split(*configs, ","), *name, *out, *limit, *repeat); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, c vlm.Config, configs []string, name, out string, limit, repeat int) error {
	var files []file
	if err := json.NewDecoder(os.Stdin).Decode(&files); err != nil {
		return err
	}
	if limit > 0 {
		files = files[:min(limit, len(files))]
	}
	server, err := c.Open(ctx)
	if err != nil {
		return err
	}
	defer server.Close()
	journal, err := vlm.OpenJournal(filepath.Join(out, name+".journal"))
	if err != nil {
		return err
	}
	defer journal.Close()
	if journal.Answers()+journal.Pending()+journal.Damaged > 0 {
		log.Printf("resuming: %d answers kept, %d requests were interrupted, %d damaged lines", journal.Answers(), journal.Pending(), journal.Damaged)
	}
	model := &vlm.Remembering{Model: server, Journal: journal, Settings: server.Settings()}
	eyes := vlm.NewPreparer(server.Side())
	defer eyes.Close()
	ready, prep := map[string][]byte{}, map[string]float64{}
	var all []answer
	begin := time.Now()
	for round := range repeat {
		for _, config := range configs {
			for _, f := range files {
				a, p, err := question(f, config)
				if err != nil {
					return err
				}
				if a.Asked {
					if _, ok := prep[f.ID]; !ok {
						start := time.Now()
						b, err := eyes.Prepare(ctx, f.Source)
						if err != nil && !errors.Is(err, vlm.ErrSkipped) {
							return err
						}
						ready[f.ID], prep[f.ID] = b, float64(time.Since(start).Microseconds())/1000
						if err != nil {
							log.Printf("%s: %v", f.ID, err)
						}
					}
					if a.PrepMS = prep[f.ID]; ready[f.ID] == nil {
						a.Asked, a.Problem = false, "skipped"
					}
				}
				if a.Asked {
					if err := ask(ctx, model, server, repeat > 1, p, ready[f.ID], a); err != nil {
						return fmt.Errorf("stopped after %d of %d files, run the same command to go on: %w", len(all), len(files)*len(configs), err)
					}
				}
				all = append(all, a.answer)
			}
		}
		if repeat > 1 {
			st := server.Stats()
			log.Printf("round %d after %s: %d requests, server %d MB, starts %d, lowest %+v", round+1, time.Since(begin).Round(time.Second), st.Requests, st.PeakMB, st.Starts, st.Lowest)
		}
	}
	st := server.Stats()
	b, err := json.Marshal(map[string]any{"name": name, "settings": server.Settings(), "stats": st, "seconds": time.Since(begin).Seconds(), "answers": all})
	if err != nil {
		return err
	}
	path := filepath.Join(out, name+".json")
	if err := os.WriteFile(path+".part", b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".part", path); err != nil {
		return err
	}
	fmt.Printf("%s: %d answers in %.0f s, %d reused, %+v\n", name, len(all), time.Since(begin).Seconds(), model.Reused, st)
	return journal.End(name, len(all))
}

// counts applies the policies to every file, which needs no model.
func counts() error {
	var files []struct {
		Kind, Group string
		Evidence    evidence.FileEvidence
	}
	if err := json.NewDecoder(os.Stdin).Decode(&files); err != nil {
		return err
	}
	out := map[string]map[string]int{}
	for _, f := range files {
		s := naming.See(f.Evidence)
		r := naming.Fuse(s, naming.FuseOptions{Mentions: vision.Mentions})
		m := out[f.Kind]
		if m == nil {
			m = map[string]int{}
			out[f.Kind] = m
		}
		m["files"]++
		if r.Suggested == "" {
			m["without a name"]++
		}
		for _, p := range reason.LookPolicies {
			if ok, _ := p.Looks(s, r); ok {
				m[string(p)]++
			}
		}
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

type pending struct {
	answer
	request reason.Request
}

func question(f file, config string) (*pending, ai.Prompt, error) {
	s := naming.See(f.Evidence)
	r := naming.Fuse(s, naming.FuseOptions{Mentions: vision.Mentions})
	a := &pending{answer: answer{ID: f.ID, Config: config, Current: r.Suggested, Level: int(r.Level), Case: reason.Triage(s, r).Case}}
	for _, p := range reason.LookPolicies {
		if ok, _ := p.Looks(s, r); ok {
			a.Policy = append(a.Policy, string(p))
		}
	}
	var q reason.Request
	var err error
	if config == "m5a" {
		q, err = reason.BuildForImage(s, r)
	} else {
		task, hint, _ := strings.Cut(config, ":")
		q, err = reason.BuildLook(s, r, reason.Task(task), reason.Hint(hint))
	}
	if errors.Is(err, reason.ErrNothingToAsk) {
		return a, ai.Prompt{}, nil
	}
	a.Asked, a.request = err == nil, q
	return a, ai.Prompt{System: q.System, User: q.Prompt, Schema: q.Schema}, err
}

func ask(ctx context.Context, m *vlm.Remembering, server *vlm.Server, direct bool, p ai.Prompt, picture []byte, a *pending) error {
	p.Images = [][]byte{picture}
	before := m.Reused
	var asker vlm.Asker = m
	if direct {
		asker = server
	}
	reply, err := asker.Ask(ctx, p)
	a.Reused = m.Reused > before
	a.In, a.Out, a.Raw = reply.In, reply.Out, reply.Text
	a.ReadMS, a.WriteMS, a.WallMS = reply.Read.Milliseconds(), reply.Write.Milliseconds(), reply.Total.Milliseconds()
	var lasting vlm.Lasting
	switch {
	case errors.As(err, &lasting):
		a.Problem = lasting.Error()
		return nil
	case err != nil:
		return err
	}
	if a.Answer, err = a.request.Check(reply.Text); err != nil {
		a.Problem = err.Error()
	}
	return nil
}
