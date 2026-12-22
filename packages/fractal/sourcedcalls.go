package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
	"github.com/prusa3d/prusa-connect/sdk/fractal/prusa"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
)

// desire sends a change of properties down the tree. The node below answers
// no DES and sends no report for a change it refuses. So the change counts as
// applied once the shadow holds the requested values, and as refused when it
// does not within desireBudget (ADR-20261219-3jt rule 10).
func (p *sourced) desire(
	ctx context.Context, iface fractal.InterfaceName, instance fractal.InstanceID, props fractal.Props,
) (connectorapi.Result, error) {
	err := p.live.down.Desire(ctx, fractalnode.DesireRequest{
		Target: p.path, Interface: iface, Instance: instance, Props: props,
	})
	if err != nil {
		return connectorapi.Result{}, fmt.Errorf("change %s on %s: %w", iface, p.path, err)
	}

	key := shadow.Key{Node: p.path, Interface: iface, Instance: instance}

	waited, cancel := context.WithTimeout(ctx, desireBudget)
	defer cancel()

	poll := time.NewTicker(desirePoll)
	defer poll.Stop()

	for !p.holds(key, props) {
		select {
		case <-waited.Done():
			if err = ctx.Err(); err != nil {
				return connectorapi.Result{}, fmt.Errorf("change %s on %s: %w", iface, p.path, err)
			}

			return connectorapi.Result{OK: false, MachineReason: errNotApplied.Error()}, nil
		case <-poll.C:
		}
	}

	return connectorapi.Result{OK: true}, nil
}

// holds reports whether the shadow holds every requested value of one
// interface instance of the node.
func (p *sourced) holds(key shadow.Key, props fractal.Props) bool {
	for name, want := range props {
		got, ok := p.live.store.Prop(key, name)
		if !ok || !sameValue(got, want) {
			return false
		}
	}

	return true
}

// sameValue reports whether a reported value is the requested one. A printer
// reports a number in its own precision, so two numbers less than a half
// apart are the same. A null turns a heater off, so a reported zero is a
// null, and a name without text is a name taken off. Text is compared
// without the spaces around it.
func sameValue(got, want json.RawMessage) bool {
	var have, asked any
	if json.Unmarshal(got, &have) != nil || json.Unmarshal(want, &asked) != nil {
		return string(got) == string(want)
	}

	switch wanted := asked.(type) {
	case nil:
		return have == nil || have == float64(0)
	case float64:
		number, ok := have.(float64)

		return ok && math.Abs(number-wanted) < 0.5
	case string:
		if have == nil {
			return strings.TrimSpace(wanted) == ""
		}

		text, ok := have.(string)

		return ok && strings.TrimSpace(text) == strings.TrimSpace(wanted)
	case bool:
		return have == wanted
	}

	return string(got) == string(want)
}

// Rename writes DeviceName1.name of the printer. The server that holds it
// decides whether the name is taken (ADR-20261219-3jt rule 10). A name it
// did not apply is refused with errNotApplied.
func (p *sourced) Rename(ctx context.Context, name string) error {
	result, err := p.desire(ctx, nameIface, firstInstance, fractal.Props{nameProp: mustString(name)})
	if err != nil {
		return err
	}

	if !result.OK {
		return fmt.Errorf("rename %s: %w", p.path, errNotApplied)
	}

	return nil
}

// History reads one page of PrintHistory1.List of the printer. A node with
// no such instance has no history, and answers an empty page.
func (p *sourced) History(ctx context.Context, after string) (connectorapi.HistoryPage, error) {
	res, err := callFractalMethod(ctx, p.live.down, fractalnode.CallRequest{
		Target: p.path, Interface: historyIface, Instance: firstInstance, Method: listMethod,
		Params: []json.RawMessage{mustString(after)},
	})
	if err != nil {
		return connectorapi.HistoryPage{}, err
	}

	if res.Error != nil {
		if res.Error.Code == fractal.CodeObjectNotFound {
			return connectorapi.HistoryPage{}, nil
		}

		return connectorapi.HistoryPage{}, fmt.Errorf("%w: %s.%s answered %d: %s", errHistoryRefused,
			historyIface, listMethod, res.Error.Code, res.Error.Message)
	}

	var text string
	if err = json.Unmarshal(res.Result, &text); err != nil {
		return connectorapi.HistoryPage{}, fmt.Errorf("%w: %s.%s answered no text", errHistoryRefused,
			historyIface, listMethod)
	}

	page, err := prusa.DecodeHistoryPage(text)
	if err != nil {
		return connectorapi.HistoryPage{}, fmt.Errorf("%w: %w", errHistoryRefused, err)
	}

	return p.historyOf(page), nil
}

// historyOf is one page of PrintHistory1 as the host reads it. Next is empty
// when it is null. The state is read back from PrinterState as Printer1.state
// is.
func (p *sourced) historyOf(page prusa.HistoryPage) connectorapi.HistoryPage {
	out := connectorapi.HistoryPage{Jobs: make([]connectorapi.EndedJob, 0, len(page.Jobs))}
	if page.Next != nil {
		out.Next = *page.Next
	}

	for _, job := range page.Jobs {
		one := connectorapi.EndedJob{
			ID: job.ID, DeviceJobID: deref(job.JobNumber), Path: deref(job.Path),
			DisplayName: deref(job.DisplayName), State: p.src.reverse.PrinterState(deref(job.State)),
			Ended: time.UnixMilli(job.Ended).UTC(), Outcome: strings.ToLower(deref(job.Outcome)),
		}

		if job.Size != nil {
			one.Size = *job.Size
		}

		if job.Progress != nil {
			one.Progress = *job.Progress
		}

		if job.Started != nil {
			one.Started = time.UnixMilli(*job.Started).UTC()
		}

		out.Jobs = append(out.Jobs, one)
	}

	return out
}

// deref is the text a value names, and empty for null.
func deref(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

// mustString encodes one text as a JSON string.
func mustString(text string) json.RawMessage {
	raw, err := json.Marshal(text)
	if err != nil {
		return json.RawMessage(`""`)
	}

	return raw
}
