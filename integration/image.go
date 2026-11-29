package integration

import (
	"bytes"
	"net"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-core/process/processtest"
	"github.com/standards-lab/go-web-sdk/webtest"

	"github.com/JaimeStill/capstone-bunrei/client"
)

const (
	defaultImage = "capstone-bunrei:local"
	imageWorkDir = "/var/lib/bunrei/work"
)

// ImageLabel is the label every container and volume [RunImage] creates
// carries, so mise run image removes whatever a test leaves behind.
const ImageLabel = "capstone-bunrei.tier=image"

// Container is one running container of Bunrei's service image: its
// address and its log.
type Container struct {
	name string
	addr string
}

// RunImage runs Bunrei's service image, the one BUNREI_IMAGE names or
// capstone-bunrei:local, as a container on the host's network, so it
// reaches the compose stack and gateway on loopback as a process would.
// It points the container at the compose stack and every gateway alias at
// g as [Launch] does, serves it on a reserved loopback port, and
// mounts a fresh volume at its jobs' work_dir; the image's own base
// configuration supplies the rest, its excluded routes none. It returns
// once the liveness probe answers, failing the test with the container's
// log if the container exits or within times the processtest failsafe
// elapses first. At the test's cleanup it logs the container's log if the
// test failed, stops the container, failing the test unless it exits 0,
// and removes it and its volume.
func RunImage(t testing.TB, g *aitest.Endpoint, within int) *Container {
	t.Helper()
	image := getenv("BUNREI_IMAGE", defaultImage)
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(processtest.FreePort(t)))
	c := &Container{addr: addr}
	volume := strings.TrimSpace(docker(t, "volume", "create", "--label", ImageLabel))
	t.Cleanup(func() { docker(t, "volume", "rm", volume) })
	host, port, _ := net.SplitHostPort(addr)
	args := []string{"run", "--detach", "--network", "host", "--label", ImageLabel,
		"--volume", volume + ":" + imageWorkDir,
		"--env", "BUNREI_SERVER_HOST=" + host,
		"--env", "BUNREI_SERVER_PORT=" + port,
	}
	for _, kv := range slices.Concat(stack(), gateway(g)) {
		args = append(args, "--env", kv)
	}
	c.name = strings.TrimSpace(docker(t, append(args, image)...))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("container log:\n%s", c.Log(t))
		}
		docker(t, "stop", c.name)
		if code := strings.TrimSpace(docker(t, "inspect", "--format", "{{.State.ExitCode}}", c.name)); code != "0" {
			t.Errorf("the container exited %s on its stop, want 0:\n%s", code, c.Log(t))
		}
		docker(t, "rm", c.name)
	})
	if !Poll(within, func() bool { return webtest.Live(c.URL()) || !c.running(t) }) || !c.running(t) {
		t.Fatalf("the container never answered its liveness probe:\n%s", c.Log(t))
	}
	return c
}

func docker(t testing.TB, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("docker", args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String()
}

func (c *Container) running(t testing.TB) bool {
	return strings.TrimSpace(docker(t, "inspect", "--format", "{{.State.Running}}", c.name)) == "true"
}

// Log returns the container's log so far, its stdout and stderr
// interleaved as the service wrote them.
func (c *Container) Log(t testing.TB) string {
	t.Helper()
	cmd := exec.Command("docker", "logs", c.name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("docker logs %s: %v", c.name, err)
	}
	return string(out)
}

// URL is the container's base URL.
func (c *Container) URL() string { return "http://" + c.addr }

// Client returns a Bunrei client of the container's API.
func (c *Container) Client(t testing.TB) *client.Client {
	t.Helper()
	cl, err := client.New(c.URL()+"/api", &http.Client{Timeout: processtest.Failsafe})
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return cl
}

// Poll polls cond until it returns true, or within times the processtest
// failsafe elapses, and reports which: the bound for a wait on work slower
// than a process's, such as a container's start or a job of a real tool.
func Poll(within int, cond func() bool) bool {
	deadline := time.Now().Add(time.Duration(within) * processtest.Failsafe)
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}
