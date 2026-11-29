package app

import (
	"context"
	"io"
	"log/slog"

	"github.com/standards-lab/docinfer"
	docstorage "github.com/standards-lab/docproc/storage"
	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-core/lifecycle"
	"github.com/standards-lab/go-core/reactor"
	"github.com/standards-lab/go-database"
	"github.com/standards-lab/go-database/admin"
	"github.com/standards-lab/go-database/sweep"
	"github.com/standards-lab/go-messaging"
	"github.com/standards-lab/go-messaging/nats"
	"github.com/standards-lab/go-storage"
	"github.com/standards-lab/go-web-sdk"
	"github.com/standards-lab/sqlate"

	"github.com/JaimeStill/capstone-bunrei/domain/jobs"
	"github.com/JaimeStill/capstone-bunrei/domain/outputs"
	"github.com/JaimeStill/capstone-bunrei/domain/profiles"
	"github.com/JaimeStill/capstone-bunrei/domain/prompts"
	"github.com/JaimeStill/capstone-bunrei/domain/submissions"
	"github.com/JaimeStill/capstone-bunrei/domain/uploads"
	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/pipelines"
	"github.com/JaimeStill/capstone-bunrei/runners"
)

// App is the application layer: the dependency graph that describes the
// service and the [Nodes] that name its parts.
type App struct {
	graph *graph.Graph
	nodes Nodes
	ran   bool
}

// Nodes is the App's graph, one handle per node: the single description of
// what the service is composed of. Each layer file's define function fills
// its own part of one Nodes value, and its constructors read the lower
// layers' nodes from that same value. Each field's node or group is named
// for the field, its words lowercased and spaced, so LifecycleConfig holds
// "lifecycle config", the name the lifecycle labels its errors with; the
// field names the node, and no comment repeats it.
type Nodes struct {
	// The App's inputs (app.go): the configuration and the logger's
	// writer New was given, each the same value in every Build.
	Config *graph.Node[*config.Config]
	Writer *graph.Node[io.Writer]

	// Infrastructure (infrastructure.go). SQL is the sqlate session over
	// the database's pool, which the schema, the domain stores, and the
	// sweeper share. Content is docproc's content store and Input the
	// store of each job's staged input, both over the storage node.
	// JobJournal is the NATS broker that owns the BUNREI_JOBS stream, and
	// WorkQueue the NATS work queue that owns the BUNREI_WORK stream.
	// Runtime is go-messaging's Runtime over the job journal, built from
	// the messaging block, which runs the workers on the work queue.
	// InferenceCache is the opener of docinfer's cache on the sql, which
	// the pipelines call once, when they start. Pipelines is the lookup of
	// each profile's docinfer pipeline, over the gateway's clients, the
	// replica's bounds, and that cache; the profiles Use it, so it starts
	// before the server takes a request. StageBuilder builds docproc's
	// stages over the host's tools, and DocprocIndex is the opener of
	// docproc's PostgreSQL index on the sql. Runners is each profile's
	// docinfer job runner over one dispatcher on the work_dir, the stages,
	// that index, and the content, built at Start once the pipelines have
	// started; the resolver Uses it.
	LifecycleConfig *graph.Node[lifecycle.Config]
	Logger          *graph.Node[*slog.Logger]
	Database        *graph.Node[*database.DB]
	SQL             *graph.Node[*sqlate.DB]
	Storage         *graph.Node[*storage.Store]
	Content         *graph.Node[*docstorage.Content]
	Input           *graph.Node[*docstorage.Content]
	JobJournal      *graph.Node[*nats.Broker]
	WorkQueue       *graph.Node[*nats.Queue]
	Runtime         *graph.Node[*messaging.Runtime]
	InferenceCache  *graph.Node[func(context.Context) (docinfer.Cache, error)]
	Pipelines       *graph.Node[*pipelines.Set]
	StageBuilder    *graph.Node[runners.StageBuilder]
	DocprocIndex    *graph.Node[func(context.Context) (runners.Index, error)]
	Runners         *graph.Node[*runners.Set]

	// Admin (admin.go): the schema is one of [App.Roots] until a domain
	// node Uses it, and the server orders itself after it, so the schema
	// is current before the service takes a request.
	Schema *graph.Node[*admin.Service]

	// Domain (domain.go): the job root over the job journal; ListProfiles
	// over the pipelines and the resolver; the uploads store over the sql
	// and the storage; Submit over the sql, the profiles, the input, the
	// job root, and the work queue; GetOutput over the content; the prompt
	// overrides over the sql and the pipelines' default prompts; and the
	// resolver, the runners package's Resolver over the runners and the
	// prompt overrides, which an attempt start and ListProfiles resolve a
	// profile's prompts and runner through; each ordered after the schema
	// as every domain node is. Submit, the job root,
	// ListProfiles, GetOutput, the prompt overrides, and the uploads store
	// mount their routes, the uploads store's completing Submit's
	// Complete, and the sweeper Uses the uploads store and Submit for
	// their reclaimers.
	Jobs        *graph.Node[*jobs.Service]
	Profiles    *graph.Node[*profiles.Service]
	Uploads     *graph.Node[*uploads.Service]
	Submissions *graph.Node[*submissions.Service]
	Outputs     *graph.Node[*outputs.Service]
	Prompts     *graph.Node[*prompts.Service]
	Resolver    *graph.Node[*runners.Resolver]

	// Reactors (reactors.go): the group each reactor joins with graph.In.
	// A reactor is reached by no Use, so the group is one of [App.Roots],
	// and the server orders itself after it so it stays the top layer.
	// Sweeper is go-database's sweeper over the service's reclaimers:
	// docproc's index retention, go-messaging's outbox and inbox
	// retention, the expiry of the content and input prefixes, the uploads
	// store's reclaimer of expired uploads, the expiry of the upload
	// prefix, and Submit's reclaimers of expired submission records and
	// expired completed upload records. It orders itself after the schema,
	// so its passes find the tables the migrations create. WorkWorkers is
	// the jobs block's workers members of the work queue's worker group,
	// each running the jobs worker over the resolver, and DeadLetterWorker
	// the one member of the dead-letter worker group, ending each
	// dead-lettered job; each runs through the runtime's Work on the work
	// queue and orders itself after the schema and the runners, so it
	// starts after the pipelines and the dispatcher and drains before them.
	Reactors         *graph.Group
	Sweeper          *graph.Node[*sweep.Sweeper]
	WorkWorkers      *graph.Node[Members]
	DeadLetterWorker *graph.Node[*reactor.Reactor[event.Event]]

	// The request edge (server.go).
	Readiness *graph.Node[*lifecycle.Readiness]
	Router    *graph.Node[*web.Router]
	Server    *graph.Node[*web.Server]
}

// New describes the graph over cfg and a writer for the service's logger,
// and returns the App. It is cold: it constructs nothing and cannot fail;
// [App.Run] builds. cfg and w are fixed-value nodes, the config node and
// the writer node, which the layers reach with Use like any other; then
// each layer file describes its nodes, lowest first, so every handle a
// Define line orders after is already defined.
func New(cfg *config.Config, w io.Writer) *App {
	a := &App{graph: graph.New()}
	a.nodes.Config = a.graph.Value("config", cfg)
	a.nodes.Writer = a.graph.Value("writer", w)
	defineInfrastructure(a.graph, &a.nodes)
	defineAdmin(a.graph, &a.nodes)
	defineDomain(a.graph, &a.nodes)
	defineReactors(a.graph, &a.nodes)
	defineServer(a.graph, &a.nodes)
	return a
}

// Graph returns the graph Run builds from, as [New] described it. The
// service itself never calls it; it is published so a caller can, before
// Run, observe what the Build constructs with graph.Graph.Observe, or
// Replace a node's constructor with a substitute.
func (a *App) Graph() *graph.Graph { return a.graph }

// Nodes returns a handle on each of a's graph nodes, for a caller's Replace
// or Observe.
func (a *App) Nodes() Nodes { return a.nodes }

// Roots returns the service's root set, the nodes a Build of the whole
// service starts from: the server, which reaches the router, the readiness,
// the logger, the writer node, the config node, and through the routes the
// domain nodes and the infrastructure they Use, the pipelines among them;
// the reactors group, whose members no Use reaches, and through the work
// workers the runners; and the schema, which reaches the database.
// [App.Run] builds this set plus the lifecycle config node the Coordinator
// is configured from.
func (a *App) Roots() []graph.Ref {
	n := a.nodes
	return []graph.Ref{n.Server, n.Reactors, n.Schema}
}

// Run runs the service as a web.Service over [App.Roots] until ctx ends,
// and returns the process exit code. It builds the root set and the
// lifecycle config node and hands the System to a lifecycle Coordinator
// configured from that node. Once the server has bound, it logs "server
// ready" with the bound address. It logs "server stopped" and returns 0
// after a clean drain, or logs "service failed" with the error, which
// names the failing node, and returns 1 on a startup, runtime, or shutdown
// failure. A Build failure is written to stderr instead, as "service
// failed: " and the error, since the logger node may be what failed. An
// App runs once: a second Run panics before it builds anything.
func (a *App) Run(ctx context.Context, stderr io.Writer) int {
	if a.ran {
		panic("app: Run called twice; an App runs once")
	}
	a.ran = true

	n := a.nodes
	return web.Service{
		Graph:           a.graph,
		LifecycleConfig: n.LifecycleConfig,
		Logger:          n.Logger,
		Server:          n.Server,
		Roots:           a.Roots(),
	}.Run(ctx, stderr)
}
