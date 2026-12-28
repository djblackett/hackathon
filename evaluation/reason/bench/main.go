// Command bench runs the shipped triage, requests and answer checks over
// recorded evidence, so that every method sees the same files. Evaluation only.
//
//	bench triage < cases.json > triage.jsonl
//	bench requests -configs select:2,generate:4 < cases.json
//	bench recheck -out answers.jsonl < cases.json > rechecked.jsonl   # today's rules, recorded answers
//	bench ask -model qwen3:1.7b -configs select:2,generate:3,baseline -out answers.jsonl < cases.json
//
// "baseline" is the existing AI client with its own prompt, unchanged.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/config"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

type file struct {
	ID       string                `json:"id"`
	Evidence evidence.FileEvidence `json:"evidence"`
	Image    string                `json:"image,omitempty"` // a small JPEG made by cases.py
}

type triage struct {
	ID       string             `json:"id"`
	Verdict  reason.Verdict     `json:"verdict"`
	Asks     map[string]bool    `json:"asks"`
	Gap      naming.Gap         `json:"gap"`
	Level    int                `json:"level"`
	Suggest  string             `json:"suggest"`
	Names    []naming.FusedName `json:"names"`
	Offered  []string           `json:"offered"` // what a request would list
	Withheld []string           `json:"withheld"`
	Bytes    map[string]int     `json:"bytes"` // prompt size per detail
}

type answer struct {
	ID       string        `json:"id"`
	Model    string        `json:"model"`
	Config   string        `json:"config"`
	Asked    bool          `json:"asked"`
	Answer   reason.Answer `json:"answer"`
	Problem  string        `json:"problem,omitempty"`
	Raw      string        `json:"raw,omitempty"`
	Withheld []string      `json:"withheld,omitempty"`
	In       int           `json:"in"`
	Out      int           `json:"out"`
	LoadMS   float64       `json:"loadMs"`
	ReadMS   float64       `json:"readMs"`
	WriteMS  float64       `json:"writeMs"`
	WallMS   float64       `json:"wallMs"`
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("bench triage|requests|recheck|ask")
	}
	fs := flag.NewFlagSet("ask", flag.ExitOnError)
	model := fs.String("model", "", "installed local model")
	configs := fs.String("configs", "select:2", "task:detail, image or baseline, separated by commas")
	out := fs.String("out", "", "answers are appended here, and existing ones are kept")
	fs.Parse(os.Args[2:])
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	var files []file
	if err := json.Unmarshal(raw, &files); err != nil {
		log.Fatal(err)
	}
	if os.Args[1] == "triage" {
		enc := json.NewEncoder(os.Stdout)
		for _, f := range files {
			if err := enc.Encode(sort(f)); err != nil {
				log.Fatal(err)
			}
		}
		return
	}
	if os.Args[1] == "requests" { // what performance.py sends
		enc := json.NewEncoder(os.Stdout)
		for _, config := range strings.Split(*configs, ",") {
			task, detail, _ := strings.Cut(config, ":")
			d, _ := strconv.Atoi(detail)
			for _, f := range files {
				s, r := fuse(f)
				if q, err := reason.Build(s, r, reason.Task(task), reason.Detail(d)); err == nil {
					if err := enc.Encode(map[string]any{"config": config, "system": q.System, "user": q.Prompt, "schema": q.Schema}); err != nil {
						log.Fatal(err)
					}
				}
			}
		}
		return
	}
	if os.Args[1] == "recheck" {
		if err := recheck(files, *out); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := ask(files, *model, strings.Split(*configs, ","), *out); err != nil {
		log.Fatal(err)
	}
}

func fuse(f file) (naming.Seen, naming.Fused) {
	s := naming.See(f.Evidence)
	return s, naming.Fuse(s, naming.FuseOptions{Mentions: vision.Mentions})
}

func sort(f file) triage {
	s, r := fuse(f)
	t := triage{ID: f.ID, Verdict: reason.Triage(s, r), Asks: map[string]bool{}, Level: int(r.Level), Suggest: r.Suggested, Names: r.Names, Bytes: map[string]int{}}
	for _, p := range []reason.Policy{reason.Never, reason.Always, reason.Unnamed, reason.Vague, reason.Doubt, reason.Combined} {
		t.Asks[string(p)], _ = p.Asks(s, r)
	}
	if u := naming.Escalate(s, r); u != nil {
		t.Gap = u.Gap
	}
	for d := reason.Names; d <= reason.Content; d++ {
		if q, err := reason.Build(s, r, reason.Generate, d); err == nil {
			t.Bytes[strconv.Itoa(int(d))] = len(q.System) + len(q.Prompt)
			t.Withheld = q.Withheld
			t.Offered = nil
			for _, c := range q.Candidates {
				t.Offered = append(t.Offered, c.Base)
			}
		}
	}
	return t
}

// recheck applies the current rules to recorded answers. It cannot repeat what
// depends on two answers or on the older client, so those stay as they are.
func recheck(files []file, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	byID := map[string]file{}
	for _, f := range files {
		byID[f.ID] = f
	}
	enc := json.NewEncoder(os.Stdout)
	for dec := json.NewDecoder(bytes.NewReader(b)); dec.More(); {
		var a answer
		if err := dec.Decode(&a); err != nil {
			return err
		}
		task, detail, structured := strings.Cut(a.Config, ":")
		if f, ok := byID[a.ID]; ok && a.Raw != "" && (structured && task != "agree" || a.Config == "image") {
			s, r := fuse(f)
			d, _ := strconv.Atoi(detail)
			q, err := reason.BuildForImage(s, r)
			if structured {
				q, err = reason.Build(s, r, reason.Task(task), reason.Detail(d))
			}
			if err != nil {
				return err
			}
			a.Answer, a.Problem = reason.Answer{}, ""
			if a.Answer, err = q.Check(a.Raw); err != nil {
				a.Problem = err.Error()
			}
		}
		if err := enc.Encode(a); err != nil {
			return err
		}
	}
	return nil
}

func ask(files []file, model string, configs []string, path string) error {
	host := os.Getenv("OLLAMA_HOST")
	ctx := context.Background()
	local, err := ai.NewLocal(ctx, host, model)
	if err != nil {
		return err
	}
	done := map[string]bool{}
	if old, err := os.ReadFile(path); err == nil {
		dec := json.NewDecoder(bytes.NewReader(old))
		for {
			var a answer
			if dec.Decode(&a) != nil {
				break
			}
			done[a.ID+"|"+a.Model+"|"+a.Config] = true
		}
	}
	w, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer w.Close()
	enc := json.NewEncoder(w)
	// Load the model before anything is timed.
	if _, err := local.Ask(ctx, ai.Prompt{User: "Answer with {}.", Schema: json.RawMessage(`{"type":"object"}`), MaxTokens: 8}); err != nil {
		log.Print("warm-up: ", err)
	}
	for _, config := range configs { // one kind of request at a time, as a batch would run
		for _, f := range files {
			if done[f.ID+"|"+model+"|"+config] {
				continue
			}
			a := answer{ID: f.ID, Model: model, Config: config}
			start := time.Now()
			if strings.HasPrefix(config, "baseline") {
				err = conventional(ctx, f, model, host, config == "baseline", &a)
			} else {
				err = structured(ctx, f, local, config, &a)
			}
			if err != nil {
				return err
			}
			a.WallMS = ms(time.Since(start))
			if err := enc.Encode(a); err != nil {
				return err
			}
		}
	}
	return nil
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func structured(ctx context.Context, f file, local *ai.Local, config string, a *answer) error {
	s, r := fuse(f)
	var q reason.Request
	var err error
	p := ai.Prompt{}
	if config == "image" {
		if f.Image == "" {
			return nil
		}
		if q, err = reason.BuildForImage(s, r); err == nil {
			b, err := os.ReadFile(f.Image)
			if err != nil {
				return err
			}
			p.Images = [][]byte{b}
		}
	} else {
		task, detail, _ := strings.Cut(config, ":")
		d, err2 := strconv.Atoi(detail)
		if err2 != nil {
			return err2
		}
		if task == "agree" { // choose twice, in both orders
			if q, err = reason.Build(s, r, reason.Select, reason.Detail(d)); err == nil {
				return twice(ctx, local, q, a)
			}
		} else {
			q, err = reason.Build(s, r, reason.Task(task), reason.Detail(d))
		}
	}
	if errors.Is(err, reason.ErrNothingToAsk) {
		return nil
	} else if err != nil {
		return err
	}
	a.Asked, a.Withheld = true, q.Withheld
	p.System, p.User, p.Schema = q.System, q.Prompt, q.Schema
	reply, err := local.Ask(ctx, p)
	a.In, a.Out, a.LoadMS, a.ReadMS, a.WriteMS, a.Raw = reply.In, reply.Out, ms(reply.Load), ms(reply.Read), ms(reply.Write), reply.Text
	if err != nil && reply.In == 0 {
		return err // the service is gone, which says nothing about the model
	}
	if err != nil {
		a.Problem = err.Error()
		return nil
	}
	if a.Answer, err = q.Check(reply.Text); err != nil {
		a.Problem = err.Error()
	}
	return nil
}

// twice keeps a choice only when it does not depend on the order.
func twice(ctx context.Context, local *ai.Local, q reason.Request, a *answer) error {
	a.Asked, a.Withheld = true, q.Withheld
	var got [2]reason.Answer
	for i, q := range []reason.Request{q, q.Reversed()} {
		reply, err := local.Ask(ctx, ai.Prompt{System: q.System, User: q.Prompt, Schema: q.Schema})
		a.In, a.Out, a.LoadMS, a.ReadMS, a.WriteMS, a.Raw = a.In+reply.In, a.Out+reply.Out, a.LoadMS+ms(reply.Load), a.ReadMS+ms(reply.Read), a.WriteMS+ms(reply.Write), a.Raw+reply.Text
		if err != nil && reply.In == 0 {
			return err
		}
		if err == nil {
			got[i], err = q.Check(reply.Text)
		}
		if err != nil {
			a.Problem = err.Error()
			return nil
		}
	}
	a.Answer = reason.Answer{Decision: reason.Abstain}
	if got[0].Name == got[1].Name {
		a.Answer = got[0]
	}
	return nil
}

// conventional calls the existing client. A forwarder in between records the
// cost and, unless told otherwise, turns off "thinking", which the client
// predates and which would use up its whole answer.
func conventional(ctx context.Context, f file, model, host string, noThinking bool, a *answer) error {
	text := plainText(f.Evidence)
	if text == "" {
		return nil
	}
	a.Asked = true
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			return
		}
		if noThinking {
			body["think"] = false
		}
		b, _ := json.Marshal(body)
		resp, err := http.Post(host, "application/json", bytes.NewReader(b))
		if err != nil {
			http.Error(w, "", 502)
			return
		}
		defer resp.Body.Close()
		reply, _ := io.ReadAll(resp.Body)
		var m struct {
			Response string
			In       int           `json:"prompt_eval_count"`
			Out      int           `json:"eval_count"`
			Load     time.Duration `json:"load_duration"`
			Read     time.Duration `json:"prompt_eval_duration"`
			Write    time.Duration `json:"eval_duration"`
		}
		if json.Unmarshal(reply, &m) == nil {
			a.In, a.Out, a.LoadMS, a.ReadMS, a.WriteMS, a.Raw = m.In, m.Out, ms(m.Load), ms(m.Read), ms(m.Write), m.Response
		}
		w.WriteHeader(resp.StatusCode)
		w.Write(reply)
	}))
	defer relay.Close()
	client, err := ai.NewClient(config.Config{Context: ctx, OllaHost: relay.URL + "/api/generate"}, true, model)
	if err != nil {
		return err
	}
	name, err := client.SuggestFilenameFromEvidence(text)
	if err != nil {
		a.Problem = err.Error()
		return nil
	}
	a.Answer = reason.Answer{Decision: reason.Generated, Name: naming.Base(name, 80, false)}
	return nil
}

// plainText is the document text a conventional prompt would hold, unscreened.
func plainText(ev evidence.FileEvidence) string {
	var b strings.Builder
	if ev.Reading != nil {
		for _, r := range ev.Reading.Regions {
			b.WriteString(r.Text + "\n")
		}
	}
	b.WriteString(ev.TextPreview)
	return strings.TrimSpace(evidence.Clip(b.String(), 4000))
}
