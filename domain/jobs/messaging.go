package jobs

import (
	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docproc/dispatch"

	"github.com/JaimeStill/capstone-bunrei/client"
)

// The layers that produce a job's events, the values of client.ExtLayer.
const (
	LayerBunrei   = "bunrei"
	LayerDocproc  = "docproc"
	LayerDocinfer = "docinfer"
)

// Source is the source of every event Bunrei appends: the service, never a replica.
const Source = "bunrei"

// TypeWork is the type of the event that puts a job on the work queue, its data a [Work].
const TypeWork = "bunrei.work"

// Work is the data of a [TypeWork] event: the ID of the job to run.
type Work struct {
	Job string `json:"job"`
}

var layers = map[string]string{
	client.TypeQueued:          LayerBunrei,
	client.TypeStarted:         LayerBunrei,
	client.TypePart:            LayerDocproc,
	client.TypeOutput:          LayerDocproc,
	client.TypeWarning:         LayerDocproc,
	client.TypeInference:       LayerDocinfer,
	client.TypeBatch:           LayerDocinfer,
	client.TypeCheckpoint:      LayerDocinfer,
	client.TypeCancelRequested: LayerBunrei,
	client.TypeCompleted:       LayerBunrei,
	client.TypeAttemptFailed:   LayerBunrei,
	client.TypeFailed:          LayerBunrei,
	client.TypeCancelled:       LayerBunrei,
}

var schemas = map[string]string{
	LayerBunrei:   "urn:standards-lab:bunrei:client:" + client.Version,
	LayerDocproc:  "urn:standards-lab:docproc:dispatch:" + dispatch.Version,
	LayerDocinfer: "urn:standards-lab:docinfer:" + docinfer.Version,
}

func (s *Service) subject(job string) string { return s.prefix + "." + job }
