package brain

import (
	"context"
	"log"
)

// bgJob is model work that runs one at a time behind the request that
// caused it, so the phone gets an answer at once and a slow CPU catches up.
type bgJob struct {
	name string
	run  func(ctx context.Context)
}

func (b *Brain) queue(name string, run func(ctx context.Context)) {
	select {
	case b.bgQ <- bgJob{name, run}:
	default:
		log.Printf("background: queue full, skipping %s", name)
	}
}

func (b *Brain) bgLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-b.bgQ:
			j.run(ctx)
		}
	}
}

// BackgroundJobs is how many jobs are waiting.
func (b *Brain) BackgroundJobs() int { return len(b.bgQ) }
