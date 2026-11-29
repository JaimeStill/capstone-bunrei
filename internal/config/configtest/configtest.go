package configtest

import (
	"encoding/json"
	"fmt"
	"net"
	"testing"

	"github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-core/logging"

	"github.com/JaimeStill/capstone-bunrei/internal/config"
)

// Minimal returns an unfinalized Config with every block's required fields
// set and nothing else, the docproc block's from DocprocSettings and the
// jobs block's work_dir a relative path no test creates: the base for tests
// that exercise Finalize themselves, under their own prefix.
func Minimal() *config.Config {
	cfg := &config.Config{}
	cfg.Database.Name = "app"
	cfg.Storage.Container = "bunrei"
	cfg.NATS.Stream = "BUNREI_JOBS"
	cfg.NATS.Prefix = "bunrei.job"
	cfg.NATSQueue.Stream = "BUNREI_WORK"
	cfg.NATSQueue.Subject = "bunrei.work"
	cfg.NATSQueue.DeadLetter = "bunrei.work.dead"
	cfg.Messaging.Source = "bunrei"
	if err := json.Unmarshal([]byte(DocprocSettings), &cfg.Docproc); err != nil {
		panic(err)
	}
	cfg.Jobs.WorkDir = "work"
	return cfg
}

// DocprocSettings is docproc's run settings, its settings package's keys and soffice_memory as
// JSON, every required key at cmd/docproc's starting value, soffice_memory at the base file's
// 8 GiB, and the optional keys unset.
const DocprocSettings = `{
	"tool_memory": 2147483648, "soffice_memory": 8589934592, "unit_timeout": "10m", "stream_idle": "2m",
	"max_parts": 100000, "max_bytes": 34359738368, "max_depth": 16,
	"bomb_ratio": 1000, "bomb_size": 1073741824, "archive_entries": 100000, "claim_release": "10s",
	"pdf_text": true, "pdf_max_pixels": 64000000, "frame_max_side": 2048,
	"magick_area": 256000000, "magick_memory": 1073741824, "magick_map": 2147483648, "magick_disk": 8589934592
}`

// ProfileSettings is a processing profile's settings, docinfer's profile
// package's Settings as JSON, the starting profile's over the gateway's
// vision, audio, agent, and embedding aliases.
const ProfileSettings = `{
	"vision": {
		"endpoint": "vision", "model": "vision", "prompt": "Describe the image.", "max_tokens": 2048,
		"native": {"temperature": 1.0, "top_p": 0.95, "top_k": 64}, "max_pixels": 2580480, "layer_words": 100
	},
	"transcription": {"endpoint": "audio", "model": "audio", "max_tokens": 512, "native": {"temperature": 0}},
	"extraction": {"endpoint": "agent", "model": "agent", "max_tokens": 4096, "window_runes": 100000},
	"embeddings": {
		"endpoint": "embedding", "model": "embedding", "dimensions": 1024, "tokenizer": "embedding",
		"batch": 16, "chunk_size": 480, "chunk_runes": 8192
	},
	"pending": 16, "batch_bytes": 524288, "words_per_second": 8
}`

// Aliases maps each of the gateway's aliases ProfileSettings names to
// baseURL, the API root one stand-in endpoint answers every alias at.
func Aliases(baseURL string) map[string]string {
	return map[string]string{"vision": baseURL, "audio": baseURL, "agent": baseURL, "embedding": baseURL}
}

// Profile returns a processing profile of name and version over
// ProfileSettings, in chat-mode transcription with e5's input types,
// unfinalized.
func Profile(name string, version int) config.ProfileConfig {
	return config.ProfileConfig{
		Name:              name,
		Version:           version,
		TranscriptionMode: ai.TranscribeChat,
		InputTypes: map[ai.InputType]ai.InputConvention{
			ai.InputDocument: {Prefix: "passage: "},
			ai.InputQuery:    {Prefix: "query: "},
		},
		Settings: json.RawMessage(ProfileSettings),
	}
}

// Config returns a finalized Config whose composition performs no I/O: the
// server on a loopback ephemeral port, debug logging so requests leave
// records, and the database, the object store, the NATS broker and work
// queue, and the gateway's aliases each aimed at a closed loopback port, so
// each connection is refused immediately instead of timing out, and the
// store tries once rather than retrying. It serves one profile,
// standard@v1, built from Profile, and works jobs under the test's own
// temporary directory. The empty prefix disables environment
// overrides.
func Config(t *testing.T) *config.Config {
	t.Helper()
	cfg := Minimal()
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = new(int)
	cfg.Log.Level = logging.LevelDebug
	cfg.Database.Host = "127.0.0.1"
	cfg.Database.User = "app"
	port := ClosedPort(t)
	cfg.Database.Port = &port
	cfg.Storage.Endpoint = fmt.Sprintf("http://127.0.0.1:%d", ClosedPort(t))
	cfg.Storage.Account = "admin"
	cfg.Storage.Key = "secret"
	cfg.Storage.Options = map[string]string{"max_retries": "0"}
	nats := fmt.Sprintf("nats://127.0.0.1:%d", ClosedPort(t))
	cfg.NATS.URL = nats
	cfg.NATSQueue.URL = nats
	cfg.Gateway.Aliases = Aliases(fmt.Sprintf("http://127.0.0.1:%d/v1", ClosedPort(t)))
	cfg.Profiles = config.ProfilesConfig{Profile("standard", 1)}
	cfg.Jobs.WorkDir = t.TempDir()
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("finalize hermetic config: %v", err)
	}
	return cfg
}

// ClosedPort reserves an ephemeral loopback port and releases it, so a
// connection attempt against it is refused immediately.
func ClosedPort(t *testing.T) int {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	port := lis.Addr().(*net.TCPAddr).Port
	if err := lis.Close(); err != nil {
		t.Fatalf("release port: %v", err)
	}
	return port
}
