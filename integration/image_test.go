//go:build image

package integration_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"uuid"

	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docproc/dispatch"
	"github.com/standards-lab/docproc/route"
	"github.com/standards-lab/go-core/event"

	"github.com/JaimeStill/capstone-bunrei/client"
	"github.com/JaimeStill/capstone-bunrei/integration"
)

const (
	imageStart = 8
	imageJob   = 20
)

var routes = []route.Route{
	route.Document, route.Office, route.VisionConverted, route.Vision, route.Nested,
	route.OneNote, route.Archive, route.Audio, route.Video, route.Text,
}

type routed struct {
	name       string
	mediaType  string
	content    []byte
	route      route.Route
	kinds      []dispatch.OutputKind
	child      dispatch.OutputKind
	childRoute route.Route
	capability docinfer.Capability
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "image", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return b
}

const message = "From: Sender <sender@example.com>\r\n" +
	"To: Recipient <recipient@example.com>\r\n" +
	"Subject: The image tier\r\n" +
	"Date: Mon, 2 Nov 2026 10:00:00 +0000\r\n" +
	"Message-ID: <image-tier@example.com>\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"\r\n" +
	"The nested route reads this message through docproc-mail.\r\n"

func archive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(f, "The archive route unpacks this text with 7zz."); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func inputs(t *testing.T) []routed {
	return []routed{
		{"clean.pdf", "application/pdf", fixture(t, "clean.pdf"), route.Document,
			[]dispatch.OutputKind{dispatch.TextOutput, dispatch.ImageOutput}, "", "", docinfer.CapabilityVision},
		{"media.libreoffice.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			fixture(t, "media.libreoffice.docx"), route.Office,
			[]dispatch.OutputKind{dispatch.MarkdownOutput}, dispatch.ImageOutput, route.Vision, docinfer.CapabilityVision},
		{"two-images.heic", "image/heic", fixture(t, "two-images.heic"), route.VisionConverted,
			[]dispatch.OutputKind{dispatch.ImageOutput}, "", "", docinfer.CapabilityVision},
		{"oriented.webp", "image/webp", fixture(t, "oriented.webp"), route.VisionConverted,
			[]dispatch.OutputKind{dispatch.ImageOutput}, "", "", docinfer.CapabilityVision},
		{"animated.avif", "image/avif", fixture(t, "animated.avif"), route.VisionConverted,
			[]dispatch.OutputKind{dispatch.ImageOutput}, "", "", docinfer.CapabilityVision},
		{"shapes.svg", "image/svg+xml", fixture(t, "shapes.svg"), route.VisionConverted,
			[]dispatch.OutputKind{dispatch.ImageOutput}, "", "", docinfer.CapabilityVision},
		{"exif-none.png", "image/png", fixture(t, "exif-none.png"), route.Vision,
			[]dispatch.OutputKind{dispatch.ImageOutput}, "", "", docinfer.CapabilityVision},
		{"message.eml", "message/rfc822", []byte(message), route.Nested,
			[]dispatch.OutputKind{dispatch.RecordOutput, dispatch.MarkdownOutput}, "", "", ""},
		{"AlternativePackaging.one", "application/onenote", fixture(t, "AlternativePackaging.one"), route.OneNote,
			[]dispatch.OutputKind{dispatch.RecordOutput, dispatch.MarkdownOutput}, "", "", ""},
		{"bundle.zip", "application/zip", archive(t), route.Archive,
			nil, dispatch.TextOutput, route.Text, ""},
		{"tone.flac", "audio/flac", fixture(t, "tone.flac"), route.Audio,
			[]dispatch.OutputKind{dispatch.AudioOutput}, "", "", docinfer.CapabilityTranscription},
		{"pattern.mkv", "video/x-matroska", fixture(t, "pattern.mkv"), route.Video,
			[]dispatch.OutputKind{dispatch.ImageOutput, dispatch.AudioOutput}, "", "", docinfer.CapabilityTranscription},
		{"notes.txt", "text/plain", []byte("The text route reads this note as it is."), route.Text,
			[]dispatch.OutputKind{dispatch.TextOutput}, "", "", ""},
	}
}

var stageRow = regexp.MustCompile(`msg="docproc stage" route=(\S+) state=(\S+)`)

func startupRows(log string) map[route.Route]string {
	rows := map[route.Route]string{}
	for _, m := range stageRow.FindAllStringSubmatch(log, -1) {
		rows[route.Route(m[1])] = m[2]
	}
	return rows
}

func submit(t *testing.T, c *client.Client, name, mediaType string, content []byte) client.Job {
	t.Helper()
	j, err := c.Submit(context.Background(), client.Submit{
		ID:        "image-" + uuid.NewV7().String(),
		Profile:   "standard@v1",
		Name:      name,
		MediaType: mediaType,
		Content:   content,
	})
	if err != nil {
		t.Fatalf("Submit %s: %v", name, err)
	}
	return j
}

func settled(t *testing.T, c *client.Client, id string) client.Job {
	t.Helper()
	var j client.Job
	done := integration.Poll(imageJob, func() bool {
		var err error
		j, err = c.GetJob(context.Background(), id)
		if err != nil {
			t.Fatalf("GetJob %s: %v", id, err)
		}
		return !pending(j)
	})
	if !done {
		t.Fatalf("job %s still %s", id, j.State)
	}
	return j
}

type processed struct {
	parts      []dispatch.Event
	outputs    []dispatch.Event
	inferences []docinfer.Inference
}

func processedOf(t *testing.T, es []event.Event) processed {
	t.Helper()
	var p processed
	for _, e := range ofType(es, client.TypePart) {
		p.parts = append(p.parts, decodeEvent[dispatch.Event](t, e))
	}
	for _, e := range ofType(es, client.TypeOutput) {
		p.outputs = append(p.outputs, decodeEvent[dispatch.Event](t, e))
	}
	for _, e := range ofType(es, client.TypeInference) {
		p.inferences = append(p.inferences, decodeEvent[docinfer.Inference](t, e))
	}
	return p
}

func (p processed) kinds(part func(dispatch.Part) bool) []dispatch.OutputKind {
	var ks []dispatch.OutputKind
	for _, o := range p.outputs {
		if part(o.Part) && o.Output != nil {
			ks = append(ks, o.Output.Kind)
		}
	}
	return ks
}

func (p processed) answered(c docinfer.Capability) bool {
	return slices.ContainsFunc(p.inferences, func(i docinfer.Inference) bool {
		return i.Capability == c && (i.Outcome == docinfer.OutcomeDescribed || i.Outcome == docinfer.OutcomeTranscribed)
	})
}

func checkRouted(t *testing.T, in routed, j client.Job, p processed) {
	t.Helper()
	if j.State != client.StateCompleted {
		t.Fatalf("%s: job %s = %s (%s), want completed", in.name, j.ID, j.State, j.Error)
	}
	var input *dispatch.Event
	for i, e := range p.parts {
		if e.Outcome == dispatch.Failed {
			t.Errorf("%s: part %s (%s) failed: %s", in.name, e.Part.ID, e.Part.ContentType.Route, e.Reason)
		}
		if e.Part.ID == "/" {
			input = &p.parts[i]
		}
	}
	if input == nil {
		t.Fatalf("%s: no part event for the input among %d", in.name, len(p.parts))
	}
	if input.Outcome != dispatch.Prepared || input.Part.ContentType.Route != in.route {
		t.Errorf("%s: the input %s to %s (%s), want prepared to %s",
			in.name, input.Outcome, input.Part.ContentType.Route, input.Reason, in.route)
	}
	kinds := p.kinds(func(part dispatch.Part) bool { return part.ID == "/" })
	for _, k := range in.kinds {
		if !slices.Contains(kinds, k) {
			t.Errorf("%s: the input's outputs are %v, want a %s output", in.name, kinds, k)
		}
	}
	if in.child != "" {
		children := p.kinds(func(part dispatch.Part) bool { return part.Parent == "/" })
		if input.Children == 0 || !slices.Contains(children, in.child) {
			t.Errorf("%s: %d children, their outputs %v; want a child with a %s output", in.name, input.Children, children, in.child)
		}
		for _, e := range p.parts {
			if r := e.Part.ContentType.Route; e.Part.Parent == "/" && r != "" && r != in.childRoute {
				t.Errorf("%s: child %s (%s) routed to %s, want %s", in.name, e.Part.ID, e.Part.ContentType.Kind, r, in.childRoute)
			}
		}
	}
	if in.capability != "" && !p.answered(in.capability) {
		t.Errorf("%s: inferences %+v, want a %s answered", in.name, p.inferences, in.capability)
	}
}

func hostileSVG(listener string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="64" height="64">
  <rect width="64" height="64" fill="#ffffff"/>
  <image href="/app/config.json" x="0" y="0" width="64" height="64"/>
  <image href="file:///app/config.json" x="0" y="0" width="64" height="64"/>
  <image href="/usr/share/pixmaps/debian-logo.png" x="0" y="0" width="64" height="64"/>
  <image href="file:///usr/share/pixmaps/debian-logo.png" x="0" y="0" width="64" height="64"/>
  <image href="%[1]s/picture.png" x="0" y="0" width="64" height="64"/>
  <image xlink:href="%[1]s/picture.png" x="0" y="0" width="64" height="64"/>
</svg>
`, listener)
}

func allWhite(t *testing.T, b []byte) bool {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("decode the rendered picture: %v", err)
	}
	r := img.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if cr, cg, cb, ca := img.At(x, y).RGBA(); cr != 0xffff || cg != 0xffff || cb != 0xffff || ca != 0xffff {
				return false
			}
		}
	}
	return true
}

func TestImage_EveryRouteIsWiredAndEachInputCompletes(t *testing.T) {
	g := newInference(t, nil)
	var connections atomic.Int64
	picture := fixture(t, "exif-none.png")
	listener := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	listener.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			connections.Add(1)
		}
	}
	listener.Start()
	t.Cleanup(listener.Close)

	ct := integration.RunImage(t, g.Endpoint, imageStart)
	c := ct.Client(t)

	rows := startupRows(ct.Log(t))
	for _, r := range routes {
		if rows[r] != string(dispatch.Wired) {
			t.Errorf("startup log: route %s state %q, want wired", r, rows[r])
		}
	}
	if len(rows) != len(routes) {
		t.Errorf("startup log: %d routes %v, want the %d docproc routes", len(rows), rows, len(routes))
	}

	js := jetStream(t)
	ins := inputs(t)
	jobs := make([]client.Job, len(ins))
	for i, in := range ins {
		jobs[i] = submit(t, c, in.name, in.mediaType, in.content)
	}
	hostile := submit(t, c, "hostile.svg", "image/svg+xml", []byte(hostileSVG(listener.URL)))

	for i, in := range ins {
		t.Run(string(in.route)+"/"+in.name, func(t *testing.T) {
			j := settled(t, c, jobs[i].ID)
			checkRouted(t, in, j, processedOf(t, jobEvents(t, js, j.ID)))
		})
	}

	t.Run("hostile SVG", func(t *testing.T) {
		j := settled(t, c, hostile.ID)
		p := processedOf(t, jobEvents(t, js, j.ID))
		checkRouted(t, routed{name: "hostile.svg", route: route.VisionConverted,
			kinds: []dispatch.OutputKind{dispatch.ImageOutput}, capability: docinfer.CapabilityVision}, j, p)
		if n := connections.Load(); n != 0 {
			t.Errorf("the listener saw %d connections, want none", n)
		}
		for _, o := range p.outputs {
			if o.Output == nil || o.Output.Kind != dispatch.ImageOutput {
				continue
			}
			rc, err := c.GetOutput(context.Background(), o.Output.SHA256)
			if err != nil {
				t.Fatalf("GetOutput %s: %v", o.Output.SHA256, err)
			}
			b, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatalf("read output %s: %v", o.Output.SHA256, err)
			}
			if !allWhite(t, b) {
				t.Errorf("the rendered picture %s carries more than the white background", o.Output.SHA256)
			}
			if !slices.ContainsFunc(p.inferences, func(i docinfer.Inference) bool {
				return slices.Contains(i.ContentSHA256, o.Output.SHA256)
			}) {
				t.Errorf("no vision inference took the rendered picture %s", o.Output.SHA256)
			}
		}
	})

	if strings.Contains(ct.Log(t), "level=ERROR") {
		t.Errorf("the container logged an error")
	}
}
