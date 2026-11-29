package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	docprocpg "github.com/standards-lab/docproc/postgres"
	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-core/reactor"
	"github.com/standards-lab/go-database/sweep"
	"github.com/standards-lab/go-messaging"
	msgpg "github.com/standards-lab/go-messaging/postgres"

	"github.com/JaimeStill/capstone-bunrei/domain/jobs"
	"github.com/JaimeStill/capstone-bunrei/expiry"
	"github.com/JaimeStill/capstone-bunrei/internal/config"
)

const (
	workGroup       = "work"
	deadLetterGroup = "work-dead"
)

func defineReactors(g *graph.Graph, n *Nodes) {
	n.Reactors = g.Group("reactors")
	n.Sweeper = g.Define("sweeper", n.newSweeper, graph.In(n.Reactors), graph.After(n.Schema))
	n.WorkWorkers = g.Define("work workers", n.newWorkWorkers, graph.In(n.Reactors), graph.After(n.Schema))
	n.DeadLetterWorker = g.Define("dead letter worker", n.newDeadLetterWorker, graph.In(n.Reactors),
		graph.After(n.Schema, n.Runners))
}

func (n *Nodes) newSweeper(s *graph.Scope) (*sweep.Sweeper, error) {
	cfg := s.Use(n.Config)
	db := s.Use(n.SQL)
	store := s.Use(n.Storage)
	ages := cfg.Sweep

	index, err := docprocpg.NewRetention(db, ages.IndexAge.Duration())
	if err != nil {
		return nil, fmt.Errorf("index retention: %w", err)
	}
	outbox, err := msgpg.OutboxRetention(db, ages.OutboxAge.Duration())
	if err != nil {
		return nil, fmt.Errorf("outbox retention: %w", err)
	}
	inbox, err := msgpg.InboxRetention(db, ages.InboxAge.Duration())
	if err != nil {
		return nil, fmt.Errorf("inbox retention: %w", err)
	}
	content, err := expiry.New(store, *cfg.Objects.ContentPrefix, ages.ContentAge.Duration(), expiry.Options{})
	if err != nil {
		return nil, err
	}
	input, err := expiry.New(store, *cfg.Objects.InputPrefix, ages.InputAge.Duration(), expiry.Options{})
	if err != nil {
		return nil, err
	}
	uploadObjects, err := expiry.New(store, *cfg.Objects.UploadPrefix, cfg.Uploads.ObjectAge(), expiry.Options{})
	if err != nil {
		return nil, err
	}

	policy := sweep.Policy{Interval: ages.Interval.Duration(), Budget: *ages.Batch}
	regs := []sweep.Registration{
		{Name: "index", Reclaimer: index, Policy: policy},
		{Name: "outbox", Reclaimer: outbox, Policy: policy},
		{Name: "inbox", Reclaimer: inbox, Policy: policy},
		{Name: "content", Reclaimer: content, Policy: policy},
		{Name: "input", Reclaimer: input, Policy: policy},
		{Name: "uploads", Reclaimer: s.Use(n.Uploads).Reclaimer(), Policy: policy},
		{Name: "upload objects", Reclaimer: uploadObjects, Policy: policy},
		{Name: "submissions", Reclaimer: s.Use(n.Submissions).Reclaimer(), Policy: policy},
		{Name: "completed uploads", Reclaimer: s.Use(n.Submissions).UploadReclaimer(), Policy: policy},
	}
	return sweep.New(db, regs, cfg.ShutdownTimeout.Duration(), s.Use(n.Logger), sweep.Options{})
}

func (n *Nodes) newWorkWorkers(s *graph.Scope) (Members, error) {
	cfg := s.Use(n.Config)
	replica, err := os.Hostname()
	if err != nil {
		return nil, fmt.Errorf("replica: %w", err)
	}
	group := workerGroup(workGroup, "", cfg.NATSQueue.DeadLetter, cfg.Jobs.WorkWorker)
	worker := jobs.NewWorker(s.Use(n.Jobs), jobs.WorkerConfig{
		Runners:  s.Use(n.Runners),
		Profiles: s.Use(n.Profiles),
		Inputs:   s.Use(n.Input),
		Worker:   group,
		Replica:  replica,
	})
	runtime, queue := s.Use(n.Runtime), s.Use(n.WorkQueue)
	members := make(Members, *cfg.Jobs.Workers)
	for i := range members {
		if members[i], err = runtime.Work(queue, group, worker.Handle); err != nil {
			return nil, err
		}
	}
	return members, nil
}

func (n *Nodes) newDeadLetterWorker(s *graph.Scope) (*reactor.Reactor[event.Event], error) {
	cfg := s.Use(n.Config)
	dead := cfg.NATSQueue.DeadLetter
	group := workerGroup(deadLetterGroup, dead, dead+".parked", cfg.Jobs.DeadLetterWorker)
	return s.Use(n.Runtime).Work(s.Use(n.WorkQueue), group, jobs.NewDeadLetters(s.Use(n.Jobs)).Handle)
}

func workerGroup(name, subject, deadLetter string, policy config.WorkerConfig) messaging.Worker {
	backoff := make([]time.Duration, len(policy.Backoff))
	for i, d := range policy.Backoff {
		backoff[i] = d.Duration()
	}
	return messaging.Worker{
		Name:       name,
		Subject:    subject,
		MaxDeliver: *policy.MaxDeliver,
		AckWait:    policy.AckWait.Duration(),
		Backoff:    backoff,
		DeadLetter: deadLetter,
	}
}

// Members is the work workers node's value: the members of the work queue's worker group, each a
// go-core reactor that go-messaging's Runtime.Work built, so each holds one job at a time. It is
// one lifecycle participant over them: Start starts every member, Shutdown drains them together
// and joins their errors, Ready reports whether every member is ready, and Err yields each
// member's failure, closing once every member's source has returned.
type Members []*reactor.Reactor[event.Event]

// Start starts every member and joins their errors.
func (m Members) Start(ctx context.Context) error {
	errs := make([]error, len(m))
	for i, r := range m {
		errs[i] = r.Start(ctx)
	}
	return errors.Join(errs...)
}

// Shutdown drains every member at once and joins their errors.
func (m Members) Shutdown(ctx context.Context) error {
	errs := make([]error, len(m))
	var wg sync.WaitGroup
	for i, r := range m {
		wg.Go(func() { errs[i] = r.Shutdown(ctx) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// Ready reports whether every member is ready.
func (m Members) Ready() bool {
	for _, r := range m {
		if !r.Ready() {
			return false
		}
	}
	return true
}

// Err yields each member's failure, and closes once every member's source has returned.
func (m Members) Err() <-chan error {
	out := make(chan error, len(m))
	var wg sync.WaitGroup
	for _, r := range m {
		wg.Go(func() {
			for err := range r.Err() {
				out <- err
			}
		})
	}
	go func() {
		wg.Wait()
		close(out)
	}()
	return out
}
