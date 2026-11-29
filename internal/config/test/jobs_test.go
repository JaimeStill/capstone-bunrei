package config_test

import (
	"encoding/json"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/docproc/audio"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/docproc/document"
	"github.com/standards-lab/docproc/route"
	libconfig "github.com/standards-lab/go-core/config"

	"github.com/JaimeStill/capstone-bunrei/internal/config"
	"github.com/JaimeStill/capstone-bunrei/internal/config/configtest"
)

func docproc(t *testing.T, body string) config.DocprocConfig {
	t.Helper()
	var c config.DocprocConfig
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatalf("decode the docproc block: %v", err)
	}
	return c
}

func TestDocproc_FinalizeAssemblesTheRun(t *testing.T) {
	c := docproc(t, configtest.DocprocSettings)
	if err := c.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	run := c.Run
	if run.Limits != (dispatch.Limits{Parts: 100_000, Bytes: 32 << 30, Depth: 16}) {
		t.Errorf("Limits = %+v, want cmd/docproc's 100,000 parts, 32 GiB, depth 16", run.Limits)
	}
	if run.Stages.Memory != 2<<30 || run.Stages.Timeout != 10*time.Minute || run.Stages.Idle != 2*time.Minute {
		t.Errorf("Stages memory %d, timeout %s, idle %s; want 2 GiB, 10m, 2m", run.Stages.Memory, run.Stages.Timeout, run.Stages.Idle)
	}
	if run.Release != 10*time.Second {
		t.Errorf("Release = %s, want 10s", run.Release)
	}
	if run.Stages.LibreOfficeMemory != 8<<30 {
		t.Errorf("LibreOfficeMemory = %d, want soffice_memory's 8 GiB", run.Stages.LibreOfficeMemory)
	}
	if run.Stages.Concurrency != 1 || run.Stages.Document.DPI != document.DefaultDPI ||
		run.Stages.Audio.Limit != audio.DefaultWindowLimit || run.OutputWrites != 1 {
		t.Errorf("the optional keys, unset, assembled to concurrency %d, DPI %d, audio limit %s, output writes %d; want docproc's defaults",
			run.Stages.Concurrency, run.Stages.Document.DPI, run.Stages.Audio.Limit, run.OutputWrites)
	}
}

func TestDocproc_FinalizeSofficeMemoryUnsetTakesToolMemory(t *testing.T) {
	c := docproc(t, configtest.DocprocSettings)
	c.Merge(new(docproc(t, `{"soffice_memory": null, "tool_memory": 1073741824}`)))
	if err := c.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if got := c.Run.Stages.LibreOfficeMemory; got != 1<<30 {
		t.Errorf("LibreOfficeMemory = %d, want tool_memory's 1 GiB", got)
	}
}

func TestDocproc_MergeOverlaysKeyByKey(t *testing.T) {
	base := docproc(t, configtest.DocprocSettings)
	overlay := docproc(t, `{"max_parts": 50, "concurrency": 4}`)
	secrets := docproc(t, `{"max_parts": 60}`)

	base.Merge(&overlay)
	base.Merge(&secrets)
	if err := base.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if base.Run.Limits.Parts != 60 || base.Run.Stages.Concurrency != 4 {
		t.Errorf("parts %d, concurrency %d; want the last layer's 60 and the overlay's 4", base.Run.Limits.Parts, base.Run.Stages.Concurrency)
	}
	if base.Run.Limits.Bytes != 32<<30 {
		t.Errorf("Bytes = %d, want the base file's 32 GiB, which no layer above sets", base.Run.Limits.Bytes)
	}
}

func TestDocproc_FinalizeEnvOverrides(t *testing.T) {
	t.Setenv("SVC_DOCPROC_UNIT_TIMEOUT", "5m")
	t.Setenv("SVC_DOCPROC_STREAM_IDLE", `"90s"`)
	t.Setenv("SVC_DOCPROC_MAX_PARTS", "50")
	t.Setenv("SVC_DOCPROC_PDF_TEXT", "false")
	t.Setenv("SVC_DOCPROC_CONCURRENCY", "4")
	t.Setenv("SVC_DOCPROC_MAX_DEPTH", "")
	t.Setenv("BUNREI_DOCPROC_MAX_BYTES", "1")
	t.Setenv("SVC_DOCPROC_SOFFICE_MEMORY", "4294967296")

	c := docproc(t, configtest.DocprocSettings)
	if err := c.Finalize("svc"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	run := c.Run
	if run.Stages.Timeout != 5*time.Minute || run.Stages.Idle != 90*time.Second {
		t.Errorf("timeout %s, idle %s; want 5m from a plain string and 90s from a JSON string", run.Stages.Timeout, run.Stages.Idle)
	}
	if run.Limits.Parts != 50 || run.Stages.Document.Text || run.Stages.Concurrency != 4 {
		t.Errorf("parts %d, text %t, concurrency %d; want 50, false, and 4 from the variables", run.Limits.Parts, run.Stages.Document.Text, run.Stages.Concurrency)
	}
	if run.Stages.LibreOfficeMemory != 4<<30 {
		t.Errorf("LibreOfficeMemory = %d, want 4 GiB from the variable", run.Stages.LibreOfficeMemory)
	}
	if run.Limits.Depth != 16 || run.Limits.Bytes != 32<<30 {
		t.Errorf("depth %d, bytes %d; want the file's, an empty variable and another prefix setting nothing", run.Limits.Depth, run.Limits.Bytes)
	}
	want := map[string]string{
		"unit_timeout":   "SVC_DOCPROC_UNIT_TIMEOUT",
		"stream_idle":    "SVC_DOCPROC_STREAM_IDLE",
		"max_parts":      "SVC_DOCPROC_MAX_PARTS",
		"pdf_text":       "SVC_DOCPROC_PDF_TEXT",
		"concurrency":    "SVC_DOCPROC_CONCURRENCY",
		"soffice_memory": "SVC_DOCPROC_SOFFICE_MEMORY",
	}
	if !reflect.DeepEqual(c.Env, want) {
		t.Errorf("Env = %v, want %v", c.Env, want)
	}
}

func TestDocproc_FinalizeEmptyPrefixReadsNoOverride(t *testing.T) {
	t.Setenv("DOCPROC_MAX_PARTS", "50")
	t.Setenv("_DOCPROC_MAX_PARTS", "50")

	c := docproc(t, configtest.DocprocSettings)
	if err := c.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if c.Run.Limits.Parts != 100_000 || len(c.Env) != 0 {
		t.Errorf("parts %d, Env %v; want the file's 100,000 and no variable read", c.Run.Limits.Parts, c.Env)
	}
}

func TestDocproc_FinalizeNamesTheRefusedSource(t *testing.T) {
	cases := map[string]struct {
		file string
		env  map[string]string
		want string
	}{
		"a file key below zero": {
			file: `{"max_parts": -1}`,
			want: "max_parts: -1 is below zero",
		},
		"a variable below zero": {
			env:  map[string]string{"SVC_DOCPROC_MAX_DEPTH": "-2"},
			want: "SVC_DOCPROC_MAX_DEPTH: -2 is below zero",
		},
		"a variable of the wrong type": {
			env:  map[string]string{"SVC_DOCPROC_MAX_PARTS": "many"},
			want: "SVC_DOCPROC_MAX_PARTS: a JSON string isn't a whole number",
		},
		"a variable's duration that isn't one": {
			env:  map[string]string{"SVC_DOCPROC_UNIT_TIMEOUT": "soon"},
			want: `SVC_DOCPROC_UNIT_TIMEOUT: "soon" isn't a duration`,
		},
		"a variable naming no key": {
			env:  map[string]string{"SVC_DOCPROC_MAX_PAGES": "10"},
			want: `SVC_DOCPROC_MAX_PAGES: "max_pages" is not one of docproc's settings keys`,
		},
		"a file key and a variable refused together": {
			file: `{"bomb_size": 1}`,
			env:  map[string]string{"SVC_DOCPROC_BOMB_RATIO": "0"},
			want: "SVC_DOCPROC_BOMB_RATIO and bomb_size: set both above zero",
		},
		"a set zero concurrency": {
			file: `{"concurrency": 0}`,
			want: "concurrency: 0 is below 1",
		},
		"a set zero pdf_dpi from a variable": {
			env:  map[string]string{"SVC_DOCPROC_PDF_DPI": "0"},
			want: "SVC_DOCPROC_PDF_DPI: 0 is below 1",
		},
		"a set zero output_writes": {
			file: `{"output_writes": 0}`,
			want: "output_writes: 0 is below 1",
		},
		"a required key unset": {
			file: `{"magick_disk": null}`,
			want: "required keys unset: magick_disk",
		},
		"soffice_memory below zero": {
			file: `{"soffice_memory": -1}`,
			want: "soffice_memory: -1 is below zero",
		},
		"soffice_memory from a variable below zero": {
			env:  map[string]string{"SVC_DOCPROC_SOFFICE_MEMORY": "-2"},
			want: "SVC_DOCPROC_SOFFICE_MEMORY: -2 is below zero",
		},
		"soffice_memory from a variable of the wrong type": {
			env:  map[string]string{"SVC_DOCPROC_SOFFICE_MEMORY": "8GiB"},
			want: "SVC_DOCPROC_SOFFICE_MEMORY: a JSON string isn't a whole number",
		},
		"a file key docproc doesn't name": {
			file: `{"max_pages": 10}`,
			want: `unknown key "max_pages"`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			c := docproc(t, configtest.DocprocSettings)
			if tc.file != "" {
				layer := docproc(t, tc.file)
				c.Merge(&layer)
			}

			err := c.Finalize("svc")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Finalize = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestConfig_FinalizeLabelsTheDocprocBlock(t *testing.T) {
	cfg := configtest.Minimal()
	layer := docproc(t, `{"max_parts": -1}`)
	cfg.Docproc.Merge(&layer)

	err := cfg.Finalize("")
	if err == nil || !strings.HasPrefix(err.Error(), "docproc: max_parts: -1 is below zero") {
		t.Errorf("Finalize = %v, want docproc: max_parts: -1 is below zero", err)
	}
}

func TestLoad_DocprocLayersAcrossFiles(t *testing.T) {
	inDir(t, map[string]string{
		"config.json":      `{` + required + `}`,
		"config.test.json": `{"docproc": {"max_parts": 50, "pdf_dpi": 300}}`,
		"secrets.json":     `{"docproc": {"max_parts": 60}}`,
	})
	t.Setenv("BUNREI_ENV", "test")
	t.Setenv("BUNREI_DOCPROC_MAX_DEPTH", "8")
	t.Setenv("BUNREI_DOCPROC_CLAIM_RELEASE", "30s")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	run := cfg.Docproc.Run
	if run.Limits.Parts != 60 || run.Stages.Document.DPI != 300 || run.Limits.Bytes != 32<<30 {
		t.Errorf("parts %d, DPI %d, bytes %d; want the secrets file's 60, the overlay's 300, and the base file's 32 GiB",
			run.Limits.Parts, run.Stages.Document.DPI, run.Limits.Bytes)
	}
	if run.Limits.Depth != 8 || run.Release != 30*time.Second {
		t.Errorf("depth %d, release %s; want 8 and 30s from BUNREI_DOCPROC_*", run.Limits.Depth, run.Release)
	}
}

func TestLoad_DocprocRefusalNamesTheVariable(t *testing.T) {
	inDir(t, map[string]string{"config.json": `{` + required + `}`})
	t.Setenv("BUNREI_DOCPROC_UNIT_TIMEOUT", "-1m")

	_, err := config.Load()
	if err == nil || !strings.Contains(err.Error(), "docproc: BUNREI_DOCPROC_UNIT_TIMEOUT: -1m0s is below zero") {
		t.Errorf("Load = %v, want the refusal to name BUNREI_DOCPROC_UNIT_TIMEOUT", err)
	}
}

func jobs(t *testing.T, body string) config.JobsConfig {
	t.Helper()
	var c config.JobsConfig
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatalf("decode the jobs block: %v", err)
	}
	return c
}

func durations(ds ...time.Duration) []libconfig.Duration {
	out := make([]libconfig.Duration, len(ds))
	for i, d := range ds {
		out[i] = libconfig.Duration(d)
	}
	return out
}

func TestJobs_FinalizeDefaults(t *testing.T) {
	c := jobs(t, `{"work_dir": "/var/lib/bunrei/work"}`)
	if err := c.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if want := max(1, runtime.GOMAXPROCS(0)/2); *c.Workers != want {
		t.Errorf("Workers = %d, want max(1, GOMAXPROCS/2) = %d", *c.Workers, want)
	}
	if *c.CheckpointEvery != 100 || *c.IndexFlush != 256 || c.IndexLease.Duration() != 2*time.Minute {
		t.Errorf("checkpoint_every %d, index_flush %d, index_lease %s; want 100, 256, 2m", *c.CheckpointEvery, *c.IndexFlush, c.IndexLease)
	}
	if c.Exclude == nil || len(c.Exclude) != 0 || len(c.Excluded) != 0 {
		t.Errorf("Exclude %v, Excluded %v; want both empty", c.Exclude, c.Excluded)
	}
	if c.WorkDir != "/var/lib/bunrei/work" {
		t.Errorf("WorkDir = %q, want the file's", c.WorkDir)
	}
	w := c.WorkWorker
	if *w.MaxDeliver != 5 || w.AckWait.Duration() != 30*time.Second || !slices.Equal(w.Backoff, durations(30*time.Second, 2*time.Minute, 10*time.Minute)) {
		t.Errorf("work worker %d, %s, %v; want max deliver 5, ack wait 30s, backoff 30s, 2m, 10m", *w.MaxDeliver, w.AckWait, w.Backoff)
	}
	d := c.DeadLetterWorker
	if *d.MaxDeliver != 10 || d.AckWait.Duration() != 30*time.Second || !slices.Equal(d.Backoff, durations(10*time.Second, time.Minute)) {
		t.Errorf("dead-letter worker %d, %s, %v; want max deliver 10, ack wait 30s, backoff 10s, 1m", *d.MaxDeliver, d.AckWait, d.Backoff)
	}
}

func TestJobs_MergeOverlaysSetFields(t *testing.T) {
	base := jobs(t, `{"workers": 2, "work_dir": "/base", "exclude": ["video"], "work_worker": {"max_deliver": 3, "backoff": ["1s", "2s"]}}`)
	overlay := jobs(t, `{"checkpoint_every": 50, "work_dir": "/overlay", "exclude": [], "work_worker": {"backoff": ["5s"]}, "dead_letter_worker": {"ack_wait": "10s"}}`)

	base.Merge(&overlay)
	if err := base.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if *base.Workers != 2 || *base.CheckpointEvery != 50 || base.WorkDir != "/overlay" {
		t.Errorf("workers %d, checkpoint_every %d, work_dir %q; want the base's 2 and the overlay's 50 and /overlay", *base.Workers, *base.CheckpointEvery, base.WorkDir)
	}
	if len(base.Exclude) != 0 {
		t.Errorf("Exclude = %v, want the overlay's empty list", base.Exclude)
	}
	if *base.WorkWorker.MaxDeliver != 3 || !slices.Equal(base.WorkWorker.Backoff, durations(5*time.Second)) {
		t.Errorf("work worker %d, %v; want the base's 3 and the overlay's backoff whole", *base.WorkWorker.MaxDeliver, base.WorkWorker.Backoff)
	}
	if base.DeadLetterWorker.AckWait.Duration() != 10*time.Second || *base.DeadLetterWorker.MaxDeliver != 10 {
		t.Errorf("dead-letter worker %s, %d; want the overlay's 10s and the default 10", base.DeadLetterWorker.AckWait, *base.DeadLetterWorker.MaxDeliver)
	}
}

func TestJobs_FinalizeEnvOverrides(t *testing.T) {
	env := map[string]string{
		"SVC_JOBS_WORKERS":                        "6",
		"SVC_JOBS_CHECKPOINT_EVERY":               "25",
		"SVC_JOBS_WORK_DIR":                       "/srv/work",
		"SVC_JOBS_EXCLUDE":                        "video, audio",
		"SVC_JOBS_INDEX_LEASE":                    "5m",
		"SVC_JOBS_INDEX_FLUSH":                    "64",
		"SVC_JOBS_WORK_WORKER_MAX_DELIVER":        "7",
		"SVC_JOBS_WORK_WORKER_ACK_WAIT":           "45s",
		"SVC_JOBS_WORK_WORKER_BACKOFF":            "1m,5m",
		"SVC_JOBS_DEAD_LETTER_WORKER_MAX_DELIVER": "12",
		"SVC_JOBS_DEAD_LETTER_WORKER_ACK_WAIT":    "20s",
		"SVC_JOBS_DEAD_LETTER_WORKER_BACKOFF":     "15s",
	}
	for k, v := range env {
		t.Setenv(k, v)
	}

	c := jobs(t, `{"work_dir": "/file"}`)
	if err := c.Finalize("svc"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if *c.Workers != 6 || *c.CheckpointEvery != 25 || c.WorkDir != "/srv/work" || *c.IndexFlush != 64 || c.IndexLease.Duration() != 5*time.Minute {
		t.Errorf("workers %d, checkpoint_every %d, work_dir %q, index_flush %d, index_lease %s; want the variables'",
			*c.Workers, *c.CheckpointEvery, c.WorkDir, *c.IndexFlush, c.IndexLease)
	}
	if !slices.Equal(c.Excluded, []route.Route{route.Video, route.Audio}) {
		t.Errorf("Excluded = %v, want video and audio", c.Excluded)
	}
	if w := c.WorkWorker; *w.MaxDeliver != 7 || w.AckWait.Duration() != 45*time.Second || !slices.Equal(w.Backoff, durations(time.Minute, 5*time.Minute)) {
		t.Errorf("work worker %d, %s, %v; want the variables'", *w.MaxDeliver, w.AckWait, w.Backoff)
	}
	if d := c.DeadLetterWorker; *d.MaxDeliver != 12 || d.AckWait.Duration() != 20*time.Second || !slices.Equal(d.Backoff, durations(15*time.Second)) {
		t.Errorf("dead-letter worker %d, %s, %v; want the variables'", *d.MaxDeliver, d.AckWait, d.Backoff)
	}
	names := []string{
		c.Env.Workers, c.Env.CheckpointEvery, c.Env.WorkDir, c.Env.Exclude, c.Env.IndexLease, c.Env.IndexFlush,
		c.Env.WorkWorker.MaxDeliver, c.Env.WorkWorker.AckWait, c.Env.WorkWorker.Backoff,
		c.Env.DeadLetterWorker.MaxDeliver, c.Env.DeadLetterWorker.AckWait, c.Env.DeadLetterWorker.Backoff,
	}
	for _, name := range names {
		if _, ok := env[name]; !ok {
			t.Errorf("Env names %q, which no override set", name)
		}
	}
}

func TestJobs_FinalizeRequiresWorkDir(t *testing.T) {
	t.Setenv("SVC_JOBS_WORK_DIR", "")
	c := jobs(t, `{}`)

	err := c.Finalize("svc")
	if err == nil || !strings.Contains(err.Error(), "work_dir is required") {
		t.Errorf("Finalize = %v, want work_dir refused unset", err)
	}
}

func TestConfig_FinalizeRefusesAnUnsetWorkDir(t *testing.T) {
	cfg := configtest.Minimal()
	cfg.Jobs.WorkDir = ""

	err := cfg.Finalize("")
	if err == nil || !strings.HasPrefix(err.Error(), "jobs: work_dir is required") {
		t.Errorf("Finalize = %v, want jobs: work_dir is required", err)
	}
}

func TestJobs_FinalizeRejectsInvalidPolicy(t *testing.T) {
	cases := map[string]struct {
		body string
		env  string
		want string
	}{
		"workers zero":                {`{"workers": 0}`, "", "workers must be at least 1, got 0"},
		"checkpoint_every zero":       {`{"checkpoint_every": 0}`, "", "checkpoint_every must be at least 1, got 0"},
		"index_flush zero":            {`{"index_flush": 0}`, "", "index_flush must be at least 1, got 0"},
		"index_lease zero":            {`{"index_lease": "0s"}`, "", "index_lease must be positive"},
		"an unknown route":            {`{"exclude": ["vision", "fax"]}`, "", `exclude: stages: unknown route "fax"`},
		"work worker max_deliver 0":   {`{"work_worker": {"max_deliver": 0}}`, "", "work_worker: max_deliver must be at least 1, got 0"},
		"dead-letter ack_wait 0":      {`{"dead_letter_worker": {"ack_wait": "0s"}}`, "", "dead_letter_worker: ack_wait must be positive"},
		"a negative backoff":          {`{"work_worker": {"backoff": ["1s", "-1s"]}}`, "", "work_worker: backoff[1] must not be negative"},
		"an unparsable backoff entry": {`{}`, "10s,later", "dead_letter_worker: SVC_JOBS_DEAD_LETTER_WORKER_BACKOFF"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SVC_JOBS_DEAD_LETTER_WORKER_BACKOFF", tc.env)
			c := jobs(t, `{"work_dir": "/work"}`)
			layer := jobs(t, tc.body)
			c.Merge(&layer)

			err := c.Finalize("svc")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Finalize = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestMessaging_FinalizeReadsTheSource(t *testing.T) {
	t.Setenv("SVC_MESSAGING_SOURCE", "bunrei-b")
	cfg := configtest.Minimal()
	if err := cfg.Finalize("svc"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if cfg.Messaging.Source != "bunrei-b" {
		t.Errorf("Messaging.Source = %q, want bunrei-b from SVC_MESSAGING_SOURCE", cfg.Messaging.Source)
	}

	cfg = configtest.Minimal()
	cfg.Messaging.Source = ""
	if err := cfg.Finalize(""); err == nil || !strings.HasPrefix(err.Error(), "messaging: source is required") {
		t.Errorf("Finalize = %v, want messaging: source is required", err)
	}
}

func TestConfig_DevelopmentFilesStartTheJobs(t *testing.T) {
	cfg, err := loadDevelopment(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Messaging.Source != "bunrei" {
		t.Errorf("Messaging.Source = %q, want bunrei", cfg.Messaging.Source)
	}
	if cfg.Jobs.WorkDir == "" {
		t.Error("the development configuration names no work_dir")
	}
	base := docproc(t, configtest.DocprocSettings)
	if err := base.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if !reflect.DeepEqual(cfg.Docproc.Run, base.Run) {
		t.Errorf("config.json's docproc run\n%+v\nwant cmd/docproc's starting values\n%+v", cfg.Docproc.Run, base.Run)
	}
}
