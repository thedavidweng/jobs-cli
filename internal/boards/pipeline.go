package boards

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
)

// errStopped marks jobs that were never hydrated because the pipeline stopped
// first. Stopped indices always form a contiguous suffix, since workers pull
// jobs in order and no new hydration starts after the stop.
var errStopped = errors.New("boards: hydration stopped before this job started")

// detailWorkers caps concurrent detail fetches per search. Four parallel
// requests is polite for the small public boards this package scans while
// still overlapping most of the per-request latency.
const detailWorkers = 4

type pipeJob struct {
	index int
	job   *domain.Job
}

type pipeResult struct {
	index int
	job   domain.Job
	err   error
}

// detailPipeline hydrates jobs with a bounded worker pool. Results come back
// in submission order regardless of completion order. The first terminal
// hydration error cancels remaining work; because consumption is ordered, the
// first error a consumer sees is always the earliest-index one.
type detailPipeline struct {
	parent  context.Context
	ctx     context.Context
	cancel  context.CancelFunc
	stopped atomic.Bool
	in      chan pipeJob
	out     chan pipeResult
	workers sync.WaitGroup
	hydrate func(context.Context, *domain.Job) (*domain.Job, error)
}

func newDetailPipeline(ctx context.Context, hydrate func(context.Context, *domain.Job) (*domain.Job, error)) *detailPipeline {
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	p := &detailPipeline{
		parent:  parent,
		ctx:     ctx,
		cancel:  cancel,
		in:      make(chan pipeJob),
		out:     make(chan pipeResult),
		hydrate: hydrate,
	}
	for range detailWorkers {
		p.workers.Add(1)
		go p.work()
	}
	go func() {
		p.workers.Wait()
		close(p.out)
	}()
	return p
}

func (p *detailPipeline) work() {
	defer p.workers.Done()
	for pj := range p.in {
		result := pipeResult{index: pj.index}
		if p.stopped.Load() {
			result.err = errStopped
		} else {
			detail, err := p.hydrate(p.parent, pj.job)
			if err != nil {
				result.err = err
				p.stop()
			} else {
				result.job = *detail
			}
		}
		p.out <- result
	}
}

// submit queues one job for hydration, returning false once the pipeline is
// canceled or closed. Indices must be dense and increasing.
func (p *detailPipeline) submit(index int, job *domain.Job) bool {
	select {
	case p.in <- pipeJob{index: index, job: job}:
		return true
	case <-p.ctx.Done():
		return false
	}
}

// closeInput signals that no more jobs will be submitted.
func (p *detailPipeline) closeInput() { close(p.in) }

// stop prevents any further hydration and unblocks submitters. In-flight
// requests finish naturally so their genuine results stay visible, which keeps
// a later job's failure from masking an earlier one as a bare context error.
func (p *detailPipeline) stop() {
	p.stopped.Store(true)
	p.cancel()
}

// results returns results in submission order. The channel closes once all
// submitted work is finished or canceled. Consumers must read until close;
// cancellation keeps the stream short because workers stop picking up new jobs.
func (p *detailPipeline) results() <-chan pipeResult {
	ordered := make(chan pipeResult)
	go func() {
		defer close(ordered)
		pending := map[int]pipeResult{}
		next := 0
		for result := range p.out {
			pending[result.index] = result
			for {
				r, ok := pending[next]
				if !ok {
					break
				}
				delete(pending, next)
				ordered <- r
				next++
			}
		}
	}()
	return ordered
}
