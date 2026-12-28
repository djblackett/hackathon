package analyzecmd

import (
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
)

// progress prints a line now and then. It never names a file, because logs
// are kept longer and read by more people than reports.
type progress struct {
	out io.Writer

	mu          sync.Mutex
	stage       app.Stage
	began, last time.Time
	most        int
}

func (p *progress) tell(s app.Stage, done, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if s != p.stage {
		p.stage, p.began, p.last, p.most = s, now, time.Time{}, 0
	}
	if done <= p.most { // workers finish out of order
		return
	}
	p.most = done
	if done < total && now.Sub(p.last) < 2*time.Second {
		return
	}
	p.last = now
	left := ""
	if spent := now.Sub(p.began); done < total && spent > 3*time.Second {
		left = fmt.Sprintf(", about %s left at this pace", (spent / time.Duration(done) * time.Duration(total-done)).Round(time.Second))
	}
	fmt.Fprintf(p.out, "%s: %d of %d%s\n", s, done, total, left)
}
