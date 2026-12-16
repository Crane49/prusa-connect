package app

import (
	"maps"
	"slices"
)

// The steps of a transfer that is held back until the printer accepts it.
// The ones on a transfer decide under its lock, so an acceptance and a stop
// never both win.

// moveTo changes the destination of a transfer nobody has been told about. It
// reports false once the transfer is accepted, announced, stopped or settled,
// when its destination is final.
func (t *liveTransfer) moveTo(path string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.accepted || t.announced || t.cancelled || t.record.EndedMS != 0 {
		return false
	}

	t.record.Destination = path

	return true
}

// accept decides that the printer took the transfer. It reports true for its
// first caller and false once somebody stopped the transfer, so the acceptance
// and a stop of the bound never both win.
func (t *liveTransfer) accept() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.accepted || t.cancelled || t.record.EndedMS != 0 {
		return false
	}

	t.accepted = true

	return true
}

// expire stops a transfer the printer has not accepted, and reports whether it
// did. Like stop, it changes nothing once the transfer is accepted, stopped or
// settled, and it decides under the lock accept takes.
func (t *liveTransfer) expire(reason string) bool {
	t.mu.Lock()

	if t.accepted || t.cancelled || t.record.EndedMS != 0 {
		t.mu.Unlock()

		return false
	}

	t.cancelled = true
	t.expired = true
	t.reason = reason
	cancel := t.cancel
	t.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	return true
}

// taken reports whether the printer accepted the transfer.
func (t *liveTransfer) taken() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.accepted
}

// timedOut reports whether the transfer was stopped by expire: the bound ran
// out, the caller that waited was gone, or the printer's connection ended
// before it answered.
func (t *liveTransfer) timedOut() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.expired
}

// filedOn reports whether a transfer of the device has not settled, announced
// or not. A transfer that is held back has taken the printer's one place, and
// a question about whether the printer is busy counts it.
func (r *transferRegister) filedOn(device string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, entry := range r.live {
		if entry.snapshot().Device == device {
			return true
		}
	}

	return false
}

// filedDevices is every device with a transfer that has not settled, announced
// or not, in no order.
func (r *transferRegister) filedDevices() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	devices := make(map[string]struct{}, len(r.live))
	for _, entry := range r.live {
		devices[entry.snapshot().Device] = struct{}{}
	}

	return slices.Collect(maps.Keys(devices))
}
