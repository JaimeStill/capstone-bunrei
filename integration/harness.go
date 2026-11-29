package integration

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-core/process/processtest"
	"github.com/standards-lab/go-database"
	"github.com/standards-lab/go-database/postgres"
	"github.com/standards-lab/go-web-sdk/webtest"

	"github.com/JaimeStill/capstone-bunrei/internal/app"
	"github.com/JaimeStill/capstone-bunrei/internal/config"
)

const (
	defaultDatabaseHost     = "127.0.0.1"
	defaultDatabasePort     = "5443"
	defaultDatabasePassword = "app"
	defaultStorageEndpoint  = "http://127.0.0.1:8338"
	defaultStorageAccount   = "admin"
	defaultStorageKey       = "secret"
	defaultNATSURL          = "nats://127.0.0.1:4227"
	defaultWorkStream       = "BUNREI_WORK"
)

// Excluded is every docproc route the harness's service excludes, each a
// route whose tools the CI host lacks: every route but text, which needs no
// tool, and nested, whose docproc-mail is a pinned mise tool.
var Excluded = []string{"document", "office", "vision-converted", "vision", "onenote", "archive", "audio", "video"}

func jobs(workDir string) []string {
	return []string{
		"BUNREI_JOBS_WORK_DIR=" + workDir,
		"BUNREI_JOBS_EXCLUDE=" + strings.Join(Excluded, ","),
	}
}

// Token is the consumer key the harness gives every service process as
// AI_GATEWAY_TOKEN, so a test can check the requests a stand-in gateway
// received carry it.
const Token = "harness-consumer-key"

// Aliases is each alias the base configuration's gateway block names.
var Aliases = []string{"vision", "audio", "agent", "embedding"}

// Listing is the model listing of every alias in Aliases, as Torii answers
// an alias's /v1/models: the alias as the model's id, with the model its
// row serves as the root.
var Listing = []string{
	`{"id":"vision","object":"model","owned_by":"gateway","root":"nvidia/Gemma-4-26B-A4B-NVFP4"}`,
	`{"id":"audio","object":"model","owned_by":"gateway","root":"google/gemma-4-E4B-it"}`,
	`{"id":"agent","object":"model","owned_by":"gateway","root":"openai/gpt-oss-120b"}`,
	`{"id":"embedding","object":"model","owned_by":"gateway","root":"intfloat/multilingual-e5-large"}`,
}

// Torii stands in for the model gateway: one loopback endpoint, closed when
// the test ends, that answers every alias's model listing with entries,
// each a whole JSON object.
func Torii(t testing.TB, entries ...string) *aitest.Endpoint {
	t.Helper()
	return aitest.Serve(t, aitest.Routes{Models: func(context.Context, aitest.ModelsRequest) aitest.Reply {
		var r aitest.ModelsReply
		for _, e := range entries {
			r.Entries = append(r.Entries, jsontext.Value(e))
		}
		return r
	}})
}

func gateway(e *aitest.Endpoint) []string {
	env := []string{"AI_GATEWAY_TOKEN=" + Token}
	for _, alias := range Aliases {
		env = append(env, "BUNREI_GATEWAY_ALIASES_"+strings.ToUpper(alias)+"="+e.URL())
	}
	return env
}

func getenv(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func databaseHostPort() (host, port string) {
	return getenv("BUNREI_DATABASE_HOST", defaultDatabaseHost), getenv("BUNREI_DATABASE_PORT", defaultDatabasePort)
}

func databasePassword() string {
	return getenv("BUNREI_DATABASE_PASSWORD", defaultDatabasePassword)
}

// NATSURL is the compose NATS server the harness points the service's job
// journal and work queue at, so a test can inspect the streams the service
// provisions there.
func NATSURL() string {
	return getenv("BUNREI_NATS_URL", defaultNATSURL)
}

func stack() []string {
	dbHost, dbPort := databaseHostPort()
	return []string{
		"BUNREI_DATABASE_HOST=" + dbHost,
		"BUNREI_DATABASE_PORT=" + dbPort,
		"BUNREI_DATABASE_PASSWORD=" + databasePassword(),
		"BUNREI_STORAGE_ENDPOINT=" + getenv("BUNREI_STORAGE_ENDPOINT", defaultStorageEndpoint),
		"BUNREI_STORAGE_ACCOUNT=" + getenv("BUNREI_STORAGE_ACCOUNT", defaultStorageAccount),
		"BUNREI_STORAGE_KEY=" + getenv("BUNREI_STORAGE_KEY", defaultStorageKey),
		"BUNREI_NATS_URL=" + NATSURL(),
		"BUNREI_NATS_QUEUE_URL=" + getenv("BUNREI_NATS_QUEUE_URL", defaultNATSURL),
	}
}

// Main is the suite's TestMain: it builds cmd/server once, with the race
// detector so the service runs under it too, runs the tests, and removes
// the build.
func Main(m *testing.M) {
	processtest.Main(m, "./cmd/server")
}

// Options shapes one service process. The zero value runs the service on
// the base configuration file and the harness's own variables alone,
// against the compose database.
type Options struct {
	// Gateway is the stand-in gateway every alias is aimed at. Nil starts a
	// Torii answering the Listing.
	Gateway *aitest.Endpoint
	// Env appends further KEY=VALUE overrides, applied last.
	Env []string
}

// Service is one running service process: its address, its captured
// output, and its exit.
type Service struct {
	*processtest.Process
	addr   string
	client *webtest.Client
}

// Start runs the service with opts and returns once it is live: Launch
// then Ready.
func Start(t testing.TB, opts Options) *Service {
	t.Helper()
	return Launch(t, opts).Ready(t)
}

// Launch runs the service with opts on a reserved loopback port, its jobs'
// work_dir a temporary directory of the test's own and its excluded routes
// the Excluded, and returns without waiting, so a test can start several processes at once; Ready
// waits for one. Once the process has stopped, at the test's cleanup, it
// purges the process's work queue stream, BUNREI_WORK or the one
// BUNREI_NATS_QUEUE_STREAM in opts.Env names, so no job a test leaves runs
// in a later test's process.
func Launch(t testing.TB, opts Options) *Service {
	t.Helper()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(processtest.FreePort(t)))
	s := &Service{addr: addr, client: webtest.NewClient("http://" + addr)}
	stream := defaultWorkStream
	for _, kv := range opts.Env {
		if v, ok := strings.CutPrefix(kv, "BUNREI_NATS_QUEUE_STREAM="); ok {
			stream = v
		}
	}
	purgeAtCleanup(t, stream)
	s.Process = processtest.Launch(t, serviceEnvironment(t, opts, addr)...)
	return s
}

func purgeAtCleanup(t testing.TB, stream string) {
	t.Cleanup(func() {
		nc, err := natsgo.Connect(getenv("BUNREI_NATS_QUEUE_URL", defaultNATSURL))
		if err != nil {
			t.Errorf("connect to NATS to purge %s: %v", stream, err)
			return
		}
		defer nc.Close()
		js, err := jetstream.New(nc)
		if err != nil {
			t.Errorf("JetStream to purge %s: %v", stream, err)
			return
		}
		ctx := context.Background()
		st, err := js.Stream(ctx, stream)
		if errors.Is(err, jetstream.ErrStreamNotFound) {
			return
		}
		if err == nil {
			err = st.Purge(ctx)
		}
		if err != nil {
			t.Errorf("purge %s: %v", stream, err)
		}
	})
}

// Ready waits until the service's liveness probe answers, failing the test
// with the captured output if the process exits or the failsafe elapses
// first. The server is alone in the top layer of the service's graph, so a
// live probe means every node beneath it started.
func (s *Service) Ready(t testing.TB) *Service {
	t.Helper()
	s.Await(t, "liveness", func() bool { return webtest.Live(s.URL()) })
	return s
}

// Run runs the service once with opts on a reserved loopback port, as
// [Launch] configures it, waits for it to exit, and returns its stdout,
// stderr, and exit code apart: the shape of a case whose service is
// expected to exit on its own.
func Run(t testing.TB, opts Options) processtest.Result {
	t.Helper()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(processtest.FreePort(t)))
	return processtest.Run(t, processtest.Cmd{Env: serviceEnvironment(t, opts, addr)})
}

func serviceEnvironment(t testing.TB, opts Options, addr string) []string {
	t.Helper()
	if opts.Gateway == nil {
		opts.Gateway = Torii(t, Listing...)
	}
	return environment(opts, addr, t.TempDir())
}

func environment(opts Options, addr, workDir string) []string {
	host, port, _ := net.SplitHostPort(addr)
	env := []string{
		"BUNREI_ENV=",
		"BUNREI_LOG_LEVEL=debug",
		"BUNREI_LOG_FORMAT=text",
		"BUNREI_SERVER_HOST=" + host,
		"BUNREI_SERVER_PORT=" + port,
	}
	env = append(env, jobs(workDir)...)
	env = append(env, stack()...)
	env = append(env, gateway(opts.Gateway)...)
	return append(env, opts.Env...)
}

// Addr is the service's address, host:port.
func (s *Service) Addr() string { return s.addr }

// URL is the service's base URL.
func (s *Service) URL() string { return "http://" + s.addr }

// Client returns the client bound to the service, one per process so its
// connection is reused across calls.
func (s *Service) Client() *webtest.Client { return s.client }

// Database opens a pool on the compose database the harness points the
// service at, so a test can read beneath the API what no route reaches,
// such as the tables the startup migrations create. It is the harness's
// pool, not the service's, and it is shut down at cleanup.
func Database(t testing.TB) *sql.DB {
	t.Helper()
	host, port := databaseHostPort()
	p, err := strconv.Atoi(port)
	if err != nil {
		t.Fatalf("database port %q: %v", port, err)
	}
	cfg := database.Config{
		Host:     host,
		Port:     &p,
		Name:     "app",
		User:     "app",
		Password: databasePassword(),
		Options:  map[string]string{"sslmode": "disable"},
	}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("database config: %v", err)
	}
	db, err := postgres.New(cfg)
	if err != nil {
		t.Fatalf("database pool: %v", err)
	}
	if err := db.Start(context.Background()); err != nil {
		t.Fatalf("start the database pool: %v", err)
	}
	t.Cleanup(func() { _ = db.Shutdown(context.Background()) })
	return db.Conn()
}

// Compose loads the service's configuration as the binary does, from the
// module root's base file with the harness's variables pointing it at the
// compose stack, its gateway aliases at a Torii answering the Listing, and
// its jobs' work_dir at a temporary directory of the test's own and its
// excluded routes at the Excluded, and returns the App described over it, unbuilt, so a test can Build and drive
// a node no route reaches, such as the content store or the job root.
// It sets the variables and the working directory for the test's duration,
// so a test that calls it cannot run in parallel, and purges the work
// queue stream at the test's cleanup, as Launch does.
func Compose(t *testing.T) *app.App {
	t.Helper()
	t.Chdir("..")
	t.Setenv("BUNREI_ENV", "")
	for _, kv := range slices.Concat(jobs(t.TempDir()), stack(), gateway(Torii(t, Listing...))) {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load the configuration: %v", err)
	}
	purgeAtCleanup(t, cfg.NATSQueue.Stream)
	return app.New(cfg, io.Discard)
}
