package jobs

import (
	"github.com/standards-lab/docinfer"
	"github.com/standards-lab/docproc/dispatch"

	"github.com/JaimeStill/capstone-bunrei/client"
)

// TypeWork is the type of the event that puts a job on the work queue, its data a [Work].
const TypeWork = "bunrei.work"

// Work is the data of a [TypeWork] event: the ID of the job to run.
type Work struct {
	Job string `json:"job"`
}

var layers = map[string]string{
	client.TypeQueued:          client.LayerBunrei,
	client.TypeStarted:         client.LayerBunrei,
	client.TypePart:            client.LayerDocproc,
	client.TypeOutput:          client.LayerDocproc,
	client.TypeWarning:         client.LayerDocproc,
	client.TypeInference:       client.LayerDocinfer,
	client.TypeBatch:           client.LayerDocinfer,
	client.TypeCheckpoint:      client.LayerDocinfer,
	client.TypeCancelRequested: client.LayerBunrei,
	client.TypeCompleted:       client.LayerBunrei,
	client.TypeAttemptFailed:   client.LayerBunrei,
	client.TypeFailed:          client.LayerBunrei,
	client.TypeCancelled:       client.LayerBunrei,
}

var schemas = map[string]string{
	client.LayerBunrei:   "urn:standards-lab:bunrei:client:" + client.Version,
	client.LayerDocproc:  "urn:standards-lab:docproc:dispatch:" + dispatch.Version,
	client.LayerDocinfer: "urn:standards-lab:docinfer:" + docinfer.Version,
}

func (s *Service) subject(job string) string { return s.prefix + "." + job }
