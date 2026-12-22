package bridge

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/fractal/prusa"
)

// historian is the half of a Fleet that reads the job history of a device.
// The Client of sdk/deviceapi implements it.
type historian interface {
	JobHistory(ctx context.Context, params deviceapi.JobHistoryParams) (deviceapi.JobPage, error)
}

// history answers PrintHistory1.List: one page of the prints that ended on the
// device, read by the module as itself, as it reads the state it publishes. A
// host without device.job_history refuses it with CodeCommandUnknown.
func (o *owner) history(ctx context.Context, params []json.RawMessage) (json.RawMessage, error) {
	var after string
	if len(params) > 0 {
		if err := json.Unmarshal(params[0], &after); err != nil {
			return nil, answerWith(CodeValueRefused)
		}
	}

	reader, ok := o.bridge.fleet.(historian)
	if !ok {
		return nil, answerWith(CodeCommandUnknown)
	}

	read, err := reader.JobHistory(ctx, deviceapi.JobHistoryParams{
		ID: o.device, Cursor: after, Limit: prusa.MaxHistoryJobs,
	})
	if err != nil {
		o.bridge.log.WarnContext(ctx, "the job history of a printer could not be read", "device", o.device,
			"error", err.Error())

		return nil, failure(err)
	}

	page := prusa.HistoryPage{Jobs: make([]prusa.HistoryJob, 0, len(read.Items))}
	if read.Cursor != "" {
		page.Next = &read.Cursor
	}

	for _, job := range read.Items {
		if job.Ended == nil || job.ID == "" {
			continue
		}

		page.Jobs = append(page.Jobs, historyJob(job, o.bridge.mapping.PrinterState))
	}

	text, err := page.Encode()
	if err != nil {
		return nil, answerWith(CodeBridgeFailed)
	}

	return json.Marshal(text) //nolint:wrapcheck // a string always encodes.
}

// historyJob is one print of the host's history as PrintHistory1 carries it.
// state converts the word the printer reported into a value of PrinterState.
func historyJob(job deviceapi.Job, state func(word string) string) prusa.HistoryJob {
	started := job.Started.UnixMilli()
	progress := job.Progress

	out := prusa.HistoryJob{
		ID:          job.ID,
		JobNumber:   text(job.DeviceJobID),
		Path:        text(job.Path),
		DisplayName: text(job.DisplayName),
		State:       text(state(job.State)),
		Progress:    &progress,
		Ended:       job.Ended.UnixMilli(),
	}

	if !job.Started.IsZero() {
		out.Started = &started
	}

	switch job.Outcome {
	case "finished", "failed", "cancelled":
		outcome := strings.ToUpper(job.Outcome)
		out.Outcome = &outcome
	}

	return out
}

// text is a value that is not known when it is empty.
func text(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}
