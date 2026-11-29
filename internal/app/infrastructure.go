package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os/exec"

	"github.com/standards-lab/docinfer"
	docinferpg "github.com/standards-lab/docinfer/postgres"
	"github.com/standards-lab/docinfer/profile"
	docprocpg "github.com/standards-lab/docproc/postgres"
	"github.com/standards-lab/docproc/stages"
	docstorage "github.com/standards-lab/docproc/storage"
	"github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-core/lifecycle"
	"github.com/standards-lab/go-core/logging"
	"github.com/standards-lab/go-database"
	"github.com/standards-lab/go-database/postgres"
	"github.com/standards-lab/go-messaging"
	"github.com/standards-lab/go-messaging/nats"
	msgpg "github.com/standards-lab/go-messaging/postgres"
	"github.com/standards-lab/go-storage"
	"github.com/standards-lab/go-storage/s3"
	"github.com/standards-lab/sqlate"
	pgdialect "github.com/standards-lab/sqlate/postgres"

	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/pipelines"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

func defineInfrastructure(g *graph.Graph, n *Nodes) {
	n.LifecycleConfig = g.Define("lifecycle config", n.newLifecycleConfig)
	n.Logger = g.Define("logger", n.newLogger)
	n.Database = g.Define("database", n.newDatabase)
	n.SQL = g.Define("sql", n.newSQL)
	n.Storage = g.Define("storage", n.newStorage)
	n.Content = g.Define("content", n.newContent)
	n.Input = g.Define("input", n.newInput)
	n.JobJournal = g.Define("job journal", n.newJobJournal)
	n.WorkQueue = g.Define("work queue", n.newWorkQueue)
	n.Runtime = g.Define("runtime", n.newRuntime)
	n.InferenceCache = g.Define("inference cache", n.newInferenceCache)
	n.Pipelines = g.Define("pipelines", n.newPipelines)
	n.StageBuilder = g.Define("stage builder", n.newStageBuilder)
	n.DocprocIndex = g.Define("docproc index", n.newDocprocIndex)
	n.Runners = g.Define("runners", n.newRunners)
}

func (n *Nodes) newLifecycleConfig(s *graph.Scope) (lifecycle.Config, error) {
	return s.Use(n.Config).Config, nil
}

func (n *Nodes) newLogger(s *graph.Scope) (*slog.Logger, error) {
	return logging.New(s.Use(n.Writer), s.Use(n.Config).Log), nil
}

func (n *Nodes) newDatabase(s *graph.Scope) (*database.DB, error) {
	return postgres.New(s.Use(n.Config).Database)
}

func (n *Nodes) newSQL(s *graph.Scope) (*sqlate.DB, error) {
	return sqlate.Wrap(s.Use(n.Database).Conn(), pgdialect.Dialect{}), nil
}

func (n *Nodes) newStorage(s *graph.Scope) (*storage.Store, error) {
	cfg := s.Use(n.Config).Storage
	client, err := s3.New(cfg)
	if err != nil {
		return nil, err
	}
	return storage.New(client, cfg), nil
}

func (n *Nodes) newContent(s *graph.Scope) (*docstorage.Content, error) {
	objects := s.Use(n.Config).Objects
	return docstorage.New(docstorage.Config{
		Client: s.Use(n.Storage),
		Prefix: *objects.ContentPrefix,
		Renew:  objects.RenewAge.Duration(),
	})
}

func (n *Nodes) newInput(s *graph.Scope) (*docstorage.Content, error) {
	objects := s.Use(n.Config).Objects
	return docstorage.New(docstorage.Config{
		Client: s.Use(n.Storage),
		Prefix: *objects.InputPrefix,
		Renew:  objects.RenewAge.Duration(),
	})
}

func (n *Nodes) newJobJournal(s *graph.Scope) (*nats.Broker, error) {
	return nats.New(s.Use(n.Config).NATS)
}

func (n *Nodes) newWorkQueue(s *graph.Scope) (*nats.Queue, error) {
	return nats.NewQueue(s.Use(n.Config).NATSQueue)
}

func (n *Nodes) newRuntime(s *graph.Scope) (*messaging.Runtime, error) {
	cfg := s.Use(n.Config)
	return messaging.Setup{
		Config:   cfg.Messaging,
		Broker:   s.Use(n.JobJournal),
		Outbox:   msgpg.Outbox(),
		Inbox:    msgpg.Inbox(),
		Shutdown: cfg.ShutdownTimeout.Duration(),
		Logger:   s.Use(n.Logger),
	}.Build()
}

func (n *Nodes) newInferenceCache(s *graph.Scope) (func(context.Context) (docinfer.Cache, error), error) {
	db := s.Use(n.SQL)
	return func(ctx context.Context) (docinfer.Cache, error) {
		return docinferpg.New(ctx, db)
	}, nil
}

func (n *Nodes) newPipelines(s *graph.Scope) (*pipelines.Set, error) {
	cfg := s.Use(n.Config)
	openCache := s.Use(n.InferenceCache)
	b := cfg.Bounds
	bounds, err := docinfer.NewBounds(*b.Vision, *b.Transcription, *b.Extraction, *b.Embeddings)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = cfg.Gateway.ResponseHeaderTimeout.Duration()
	gateway := gatewayClients{config: cfg.Gateway, http: &http.Client{Transport: transport}}

	profiles := make([]pipelines.Profile, 0, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		clients, err := gateway.clients(p)
		if err != nil {
			return nil, fmt.Errorf("profile %q: %w", p.VersionedName(), err)
		}
		profiles = append(profiles, pipelines.Profile{
			Name:          p.VersionedName(),
			Settings:      p.Decoded,
			Specification: pipelines.Specification(p.Specification),
			Clients:       clients,
		})
	}
	return pipelines.New(pipelines.Config{
		Profiles:  profiles,
		Bounds:    bounds,
		OpenCache: openCache,
	}), nil
}

func (n *Nodes) newStageBuilder(*graph.Scope) (runners.StageBuilder, error) {
	return func(ctx context.Context, opts stages.Options) (stages.Set, error) {
		return stages.Build(ctx, exec.LookPath, opts)
	}, nil
}

func (n *Nodes) newDocprocIndex(s *graph.Scope) (func(context.Context) (runners.Index, error), error) {
	db := s.Use(n.SQL)
	jobs := s.Use(n.Config).Jobs
	return func(ctx context.Context) (runners.Index, error) {
		return docprocpg.New(ctx, docprocpg.Config{
			DB:    db,
			Lease: jobs.IndexLease.Duration(),
			Flush: *jobs.IndexFlush,
		})
	}, nil
}

func (n *Nodes) newRunners(s *graph.Scope) (*runners.Set, error) {
	cfg := s.Use(n.Config)
	set, err := runners.New(runners.Config{
		Dir:             cfg.Jobs.WorkDir,
		Run:             cfg.Docproc.Run,
		Exclude:         cfg.Jobs.Excluded,
		Build:           s.Use(n.StageBuilder),
		OpenIndex:       s.Use(n.DocprocIndex),
		Content:         s.Use(n.Content),
		Pipelines:       s.Use(n.Pipelines),
		CheckpointEvery: *cfg.Jobs.CheckpointEvery,
		Logger:          s.Use(n.Logger),
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: work_dir: %w", err)
	}
	return set, nil
}

type gatewayClients struct {
	config config.GatewayConfig
	http   *http.Client
}

func (g gatewayClients) clients(p config.ProfileConfig) (profile.Clients, error) {
	s := p.Decoded
	embedding := ai.EmbeddingProfile{InputTypes: p.InputTypes}
	var c profile.Clients
	var err error
	if s.Vision != nil {
		if c.Vision, err = g.client(s.Vision.Endpoint, ai.Options{}); err != nil {
			return c, err
		}
	}
	if s.Transcription != nil {
		if c.Transcription, err = g.client(s.Transcription.Endpoint, ai.Options{TranscriptionMode: p.TranscriptionMode}); err != nil {
			return c, err
		}
	}
	if s.Extraction != nil {
		if c.Extraction, err = g.client(s.Extraction.Endpoint, ai.Options{}); err != nil {
			return c, err
		}
	}
	if c.Embeddings, err = g.client(s.Embeddings.Endpoint, ai.Options{Embedding: embedding}); err != nil {
		return c, err
	}
	c.Tokenizer, err = g.client(s.Embeddings.Tokenizer, ai.Options{Embedding: embedding})
	return c, err
}

func (g gatewayClients) client(alias string, opts ai.Options) (*ai.Client, error) {
	r := g.config.Retry
	opts.Retry = ai.RetryPolicy{
		MaxAttempts: *r.MaxAttempts,
		BaseDelay:   r.BaseDelay.Duration(),
		MaxDelay:    r.MaxDelay.Duration(),
	}
	if token := g.config.Token; token != "" {
		opts.Token = func(context.Context) (string, error) { return token, nil }
	}
	client, err := ai.New(g.config.Aliases[alias], g.http, completions.New(completions.Options{}), opts)
	if err != nil {
		return nil, fmt.Errorf("alias %q: %w", alias, err)
	}
	return client, nil
}
