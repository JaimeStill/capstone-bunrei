package config

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/standards-lab/docproc/route"
	"github.com/standards-lab/docproc/stages"
	libconfig "github.com/standards-lab/go-core/config"
)

const (
	defaultJobsCheckpointEvery = 100
	defaultJobsIndexLease      = 2 * time.Minute
	defaultJobsIndexFlush      = 256
)

var (
	defaultWorkWorker = WorkerConfig{
		MaxDeliver: new(5),
		AckWait:    new(libconfig.Duration(30 * time.Second)),
		Backoff: []libconfig.Duration{
			libconfig.Duration(30 * time.Second), libconfig.Duration(2 * time.Minute), libconfig.Duration(10 * time.Minute),
		},
	}
	defaultDeadLetterWorker = WorkerConfig{
		MaxDeliver: new(10),
		AckWait:    new(libconfig.Duration(30 * time.Second)),
		Backoff:    []libconfig.Duration{libconfig.Duration(10 * time.Second), libconfig.Duration(time.Minute)},
	}
)

// JobsConfig is how a replica runs jobs. Workers is how many work-worker members it runs, by
// default half of GOMAXPROCS and at least 1. CheckpointEvery is the messages between a job's
// checkpoints, docinfer's job.Config.CheckpointEvery. WorkDir is the directory docproc's dispatches
// work under, required, with no default: each replica names its own. Exclude names the docproc
// routes the replica builds no stage for, empty by default; Finalize parses them into Excluded
// with docproc's stages.ParseRoutes. IndexLease and IndexFlush are docproc's PostgreSQL index's
// claim lease and buffered log items. WorkWorker is the work queue's worker group, and
// DeadLetterWorker the dead-letter worker's. Pointer fields distinguish unset from zero.
type JobsConfig struct {
	Workers          *int                `json:"workers"`
	CheckpointEvery  *int                `json:"checkpoint_every"`
	WorkDir          string              `json:"work_dir"`
	Exclude          []string            `json:"exclude"`
	Excluded         []route.Route       `json:"-"`
	IndexLease       *libconfig.Duration `json:"index_lease"`
	IndexFlush       *int                `json:"index_flush"`
	WorkWorker       WorkerConfig        `json:"work_worker"`
	DeadLetterWorker WorkerConfig        `json:"dead_letter_worker"`
	// Env records the environment-variable names Finalize composed and read.
	Env JobsEnv `json:"-"`
}

// WorkerConfig is a worker group's delivery policy, go-messaging's messaging.Worker fields of
// the same names: MaxDeliver, the attempts on one job, at least 1; AckWait, a delivery's life
// with no successful extension, positive; and Backoff, the wait after each failed attempt, the
// last repeated, none negative. A file's Backoff replaces the one beneath it whole.
type WorkerConfig struct {
	MaxDeliver *int                 `json:"max_deliver"`
	AckWait    *libconfig.Duration  `json:"ack_wait"`
	Backoff    []libconfig.Duration `json:"backoff"`
}

// JobsEnv holds the environment-variable names of the jobs block.
type JobsEnv struct {
	Workers          string
	CheckpointEvery  string
	WorkDir          string
	Exclude          string
	IndexLease       string
	IndexFlush       string
	WorkWorker       WorkerEnv
	DeadLetterWorker WorkerEnv
}

// WorkerEnv holds the environment-variable names of a worker group's policy.
type WorkerEnv struct {
	MaxDeliver string
	AckWait    string
	Backoff    string
}

// Merge overlays src's set fields onto the receiver; a set list replaces the receiver's whole.
func (c *JobsConfig) Merge(src *JobsConfig) {
	if src == nil {
		return
	}
	for _, n := range c.ints(src) {
		if *n.src != nil {
			v := **n.src
			*n.dst = &v
		}
	}
	if src.WorkDir != "" {
		c.WorkDir = src.WorkDir
	}
	if src.Exclude != nil {
		c.Exclude = src.Exclude
	}
	if src.IndexLease != nil {
		v := *src.IndexLease
		c.IndexLease = &v
	}
	c.WorkWorker.merge(&src.WorkWorker)
	c.DeadLetterWorker.merge(&src.DeadLetterWorker)
}

func (c *WorkerConfig) merge(src *WorkerConfig) {
	if src.MaxDeliver != nil {
		v := *src.MaxDeliver
		c.MaxDeliver = &v
	}
	if src.AckWait != nil {
		v := *src.AckWait
		c.AckWait = &v
	}
	if src.Backoff != nil {
		c.Backoff = src.Backoff
	}
}

type jobsInt struct {
	key      string
	dst, src **int
	def      int
	env      *string
}

func (c *JobsConfig) ints(src *JobsConfig) []jobsInt {
	if src == nil {
		src = &JobsConfig{}
	}
	return []jobsInt{
		{"workers", &c.Workers, &src.Workers, max(1, runtime.GOMAXPROCS(0)/2), &c.Env.Workers},
		{"checkpoint_every", &c.CheckpointEvery, &src.CheckpointEvery, defaultJobsCheckpointEvery, &c.Env.CheckpointEvery},
		{"index_flush", &c.IndexFlush, &src.IndexFlush, defaultJobsIndexFlush, &c.Env.IndexFlush},
	}
}

// Finalize applies the defaults, reads the block's environment overrides (<PREFIX>_JOBS_ and the
// key, upper-cased, a worker's keys under <PREFIX>_JOBS_WORK_WORKER_ and
// <PREFIX>_JOBS_DEAD_LETTER_WORKER_; a list's variable names its items separated by commas), and
// validates: work_dir set; every route exclude names one of docproc's; workers,
// checkpoint_every, index_flush, and each max_deliver at least 1; index_lease and each ack_wait
// positive; and no backoff negative. An empty prefix composes empty names, which disable the
// overrides.
func (c *JobsConfig) Finalize(envPrefix string) error {
	for _, n := range c.ints(nil) {
		if *n.dst == nil {
			*n.dst = new(n.def)
		}
		*n.env = libconfig.EnvName(envPrefix, "jobs_"+n.key)
		if err := libconfig.SetFromEnv(n.dst, *n.env, strconv.Atoi); err != nil {
			return err
		}
	}
	if c.IndexLease == nil {
		c.IndexLease = new(libconfig.Duration(defaultJobsIndexLease))
	}
	if c.Exclude == nil {
		c.Exclude = []string{}
	}
	c.Env.WorkDir = libconfig.EnvName(envPrefix, "jobs_work_dir")
	c.Env.Exclude = libconfig.EnvName(envPrefix, "jobs_exclude")
	c.Env.IndexLease = libconfig.EnvName(envPrefix, "jobs_index_lease")
	workDir := &c.WorkDir
	if err := libconfig.SetFromEnv(&workDir, c.Env.WorkDir, func(v string) (string, error) { return v, nil }); err != nil {
		return err
	}
	c.WorkDir = *workDir
	exclude := &c.Exclude
	if err := libconfig.SetFromEnv(&exclude, c.Env.Exclude, splitList); err != nil {
		return err
	}
	c.Exclude = *exclude
	if err := libconfig.SetDurationFromEnv(&c.IndexLease, c.Env.IndexLease); err != nil {
		return err
	}
	if err := c.WorkWorker.finalize(envPrefix, "jobs_work_worker", defaultWorkWorker, &c.Env.WorkWorker); err != nil {
		return fmt.Errorf("work_worker: %w", err)
	}
	if err := c.DeadLetterWorker.finalize(envPrefix, "jobs_dead_letter_worker", defaultDeadLetterWorker, &c.Env.DeadLetterWorker); err != nil {
		return fmt.Errorf("dead_letter_worker: %w", err)
	}

	var errs []error
	if c.WorkDir == "" {
		errs = append(errs, errors.New("work_dir is required: name the directory this replica's dispatches work under"))
	}
	routes, err := stages.ParseRoutes(c.Exclude)
	if err != nil {
		errs = append(errs, fmt.Errorf("exclude: %w", err))
	}
	c.Excluded = routes
	for _, n := range c.ints(nil) {
		if **n.dst < 1 {
			errs = append(errs, fmt.Errorf("%s must be at least 1, got %d", n.key, **n.dst))
		}
	}
	if *c.IndexLease <= 0 {
		errs = append(errs, fmt.Errorf("index_lease must be positive, got %s", c.IndexLease))
	}
	return errors.Join(errs...)
}

func (c *WorkerConfig) finalize(envPrefix, part string, def WorkerConfig, env *WorkerEnv) error {
	if c.MaxDeliver == nil {
		c.MaxDeliver = new(*def.MaxDeliver)
	}
	if c.AckWait == nil {
		c.AckWait = new(*def.AckWait)
	}
	if c.Backoff == nil {
		c.Backoff = append([]libconfig.Duration{}, def.Backoff...)
	}
	env.MaxDeliver = libconfig.EnvName(envPrefix, part+"_max_deliver")
	env.AckWait = libconfig.EnvName(envPrefix, part+"_ack_wait")
	env.Backoff = libconfig.EnvName(envPrefix, part+"_backoff")
	if err := libconfig.SetFromEnv(&c.MaxDeliver, env.MaxDeliver, strconv.Atoi); err != nil {
		return err
	}
	if err := libconfig.SetDurationFromEnv(&c.AckWait, env.AckWait); err != nil {
		return err
	}
	backoff := &c.Backoff
	if err := libconfig.SetFromEnv(&backoff, env.Backoff, parseDurations); err != nil {
		return err
	}
	c.Backoff = *backoff

	var errs []error
	if *c.MaxDeliver < 1 {
		errs = append(errs, fmt.Errorf("max_deliver must be at least 1, got %d", *c.MaxDeliver))
	}
	if *c.AckWait <= 0 {
		errs = append(errs, fmt.Errorf("ack_wait must be positive, got %s", c.AckWait))
	}
	for i, d := range c.Backoff {
		if d < 0 {
			errs = append(errs, fmt.Errorf("backoff[%d] must not be negative, got %s", i, d))
		}
	}
	return errors.Join(errs...)
}

func splitList(v string) ([]string, error) {
	items := strings.Split(v, ",")
	for i, item := range items {
		items[i] = strings.TrimSpace(item)
	}
	return items, nil
}

func parseDurations(v string) ([]libconfig.Duration, error) {
	items, _ := splitList(v)
	ds := make([]libconfig.Duration, len(items))
	for i, item := range items {
		if err := ds[i].Set(item); err != nil {
			return nil, err
		}
	}
	return ds, nil
}
