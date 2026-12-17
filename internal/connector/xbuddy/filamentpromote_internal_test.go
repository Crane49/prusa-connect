package xbuddy

import (
	"sync"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// A person may start to wait for a background read in the moment the printer
// takes a load. promote and markStarted then run at once, and whichever runs
// second must see the other: the read is refused, and never left to wait
// behind the load as a person's command. The two are raced many times, since
// the order that loses the read is one interleaving among many.
func TestAReadPromotedAsALoadStartsIsRefused(t *testing.T) {
	t.Parallel()

	const rounds = 5000

	for range rounds {
		load := &call{verb: VerbLoadFilament}
		read := &call{
			verb:       connectorapi.VerbSendFileInfo,
			background: true,
			result:     make(chan outcome, 1),
			settled:    make(chan struct{}),
		}
		session := &Session{queue: newCommandQueue(4), inflight: map[uint32]*call{1: load}}

		if !session.queue.push(read) {
			t.Fatal("the read was not queued")
		}

		var both sync.WaitGroup

		both.Go(func() { session.promote(read) })
		both.Go(func() { session.markStarted(load) })
		both.Wait()

		select {
		case answer := <-read.result:
			if answer.result.FaultCode != connectorapi.CommandRefusedWithoutReason.Code().String() {
				t.Fatalf("the read was answered %+v, want the filament refusal", answer)
			}
		default:
			t.Fatal("a read promoted as the load started was left waiting behind it")
		}
	}
}

// A read promoted while a load already runs is refused where it waits, on the
// background side. A person's place there would stay taken until the load
// ends, and a command the driver must still send could not be queued.
func TestAReadPromotedDuringALoadKeepsNoPersonsPlace(t *testing.T) {
	t.Parallel()

	load := &call{verb: VerbLoadFilament}
	load.taken.Store(true)

	read := &call{
		verb:       connectorapi.VerbSendFileInfo,
		background: true,
		result:     make(chan outcome, 1),
		settled:    make(chan struct{}),
	}
	session := &Session{queue: newCommandQueue(1), inflight: map[uint32]*call{1: load}}

	if !session.queue.push(read) {
		t.Fatal("the read was not queued")
	}

	session.promote(read)

	if !session.queue.push(&call{verb: VerbStopTransfer, own: true}) {
		t.Error("the driver's own command found the queue full after a refused read")
	}
}

// A person's command do queued just after the printer took a load missed the
// sweep of markStarted, so do refuses it once it is queued. A background read
// and the driver's own command wait out the load instead.
func TestACommandQueuedAsALoadStartsIsRefusedOnceQueued(t *testing.T) {
	t.Parallel()

	load := &call{verb: VerbLoadFilament}
	load.taken.Store(true)

	session := &Session{queue: newCommandQueue(4), inflight: map[uint32]*call{1: load}}
	queued := func(background, own bool) *call {
		pending := &call{
			verb:       connectorapi.VerbSendFileInfo,
			background: background,
			own:        own,
			result:     make(chan outcome, 1),
			settled:    make(chan struct{}),
		}
		if !session.queue.push(pending) {
			t.Fatal("the command was not queued")
		}

		session.refuseQueuedBehindFilament(pending)

		return pending
	}

	person, background, own := queued(false, false), queued(true, false), queued(false, true)

	select {
	case answer := <-person.result:
		if answer.result.FaultCode != connectorapi.CommandRefusedWithoutReason.Code().String() {
			t.Errorf("the person's command was answered %+v, want the filament refusal", answer)
		}
	default:
		t.Error("the person's command was left waiting behind the load")
	}

	for name, waiting := range map[string]*call{"background read": background, "own command": own} {
		select {
		case answer := <-waiting.result:
			t.Errorf("the %s was answered %+v, want it left waiting", name, answer)
		default:
		}
	}
}
