package xbuddy

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// streamDeadline is the command deadline of these cases. It is short next to
// how long the printer streams, so a command that survives it did so because a
// message was still arriving.
const streamDeadline = time.Second

// streamStep is the pause between the pieces a printer writes. gorilla puts a
// fragment on the wire whenever its 4 KiB buffer fills, so each piece is a
// kilobyte and a fragment arrives about every four steps.
const streamStep = 100 * time.Millisecond

// streamPiece is one kilobyte of filler for a message that arrives slowly.
var streamPiece = strings.Repeat("x", 1024)

// streamOpen starts one text message on the printer's side of the connection.
func streamOpen(t *testing.T, client *websocket.Conn, head string) io.WriteCloser {
	t.Helper()

	writer, err := client.NextWriter(websocket.TextMessage)
	if err != nil {
		t.Fatalf("start the message: %v", err)
	}

	if _, err = io.WriteString(writer, head); err != nil {
		t.Fatalf("write the start of the message: %v", err)
	}

	return writer
}

// A folder read that outlasts the command deadline is answered when it ends.
//
// The firmware sends a folder's FILE_INFO as one message in fragments, for as
// long as it takes to read the folder off the stick, and sends nothing before
// it. A command ended at its deadline dropped that answer, and the next try
// made the printer start the read over.
func TestAFolderStillArrivingAtTheDeadlineIsAnswered(t *testing.T) {
	t.Parallel()

	const children = 30

	printer := standHostileWith(t, nil, streamDeadline)

	listed := printer.list(t, "/usb/deep")
	id := printer.takeFrame(t)
	started := time.Now()

	writer := streamOpen(t, printer.client, fmt.Sprintf(
		`{"event":"FILE_INFO","command_id":%d,"data":{"path":"/usb/deep","name":"deep","type":"FOLDER","children":[`,
		id,
	))

	for i := range children {
		if i > 0 {
			io.WriteString(writer, ",")
		}

		fmt.Fprintf(writer, `{"path":"/usb/deep/PART%02d.GCO","name":"PART%02d.GCO","display_name":"part %02d %s",`+
			`"type":"FILE","size":1,"m_timestamp":1700000000}`, i, i, i, streamPiece)

		time.Sleep(streamStep)
	}

	if _, err := io.WriteString(writer, `]}}`); err != nil {
		t.Fatalf("finish the answer: %v", err)
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("send the last fragment: %v", err)
	}

	closed := time.Now()

	result := printer.awaitListing(t, listed)
	settledAfter := time.Since(closed)

	if result.err != nil {
		t.Fatalf("a folder that was still arriving at the command deadline failed: %v", result.err)
	}

	if got := len(result.listing.Entries); got != children {
		t.Errorf("the listing carried %d entries, want %d", got, children)
	}

	if len(result.listing.Entries) > 0 && result.listing.Entries[0].Name != "PART00.GCO" {
		t.Errorf("the first entry is %q, want PART00.GCO", result.listing.Entries[0].Name)
	}

	if streamed := closed.Sub(started); streamed < 3*streamDeadline {
		t.Errorf(
			"the answer streamed for %v, want at least 3 command deadlines, so the deadline was in the middle of it",
			streamed,
		)
	}

	if settledAfter > streamDeadline {
		t.Errorf("the command settled %v after the last fragment, want well within one command deadline", settledAfter)
	}
}

// A message that is open at the deadline and is not the command's answer ends
// the command when it ends.
//
// Only the message already arriving extends a command. The deadline is not
// restarted, so the command is not held for a second deadline after it.
func TestAMessageThatIsNotTheAnswerEndsTheCommandWhenItEnds(t *testing.T) {
	t.Parallel()

	printer := standHostileWith(t, nil, streamDeadline)

	answered := printer.list(t, "/usb")
	printer.takeFrame(t)

	writer := streamOpen(t, printer.client, `{"event":"INFO","data":{"pad":"`)

	for range 2 * int(time.Second/streamStep) {
		if _, err := io.WriteString(writer, streamPiece); err != nil {
			t.Fatalf("write a piece of the message: %v", err)
		}

		time.Sleep(streamStep)
	}

	select {
	case early := <-answered:
		t.Fatalf("the command ended at its deadline while the message was still arriving: %v", early.err)
	default:
	}

	if _, err := io.WriteString(writer, `"}}`); err != nil {
		t.Fatalf("finish the message: %v", err)
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("send the last fragment: %v", err)
	}

	closed := time.Now()

	err := printer.awaitListing(t, answered).err
	settledAfter := time.Since(closed)

	if err == nil {
		t.Fatal("a command no message answered was reported as carried out")
	}

	if !errors.Is(err, ErrCommandDeadline) {
		t.Errorf("the failure is %v, want the command deadline", err)
	}

	var refusal *fault.Fault
	if !errors.As(err, &refusal) || refusal.Code().String() != connectorapi.CommandUnanswered.Code().String() {
		t.Errorf("the failure is %v, want %s", err, connectorapi.CommandUnanswered.Code())
	}

	if settledAfter > streamDeadline {
		t.Errorf("the command settled %v after the last fragment, want well within one command deadline", settledAfter)
	}
}

// A connection that goes while the answer is still arriving past the deadline
// settles the command as a lost connection, not as a deadline.
func TestAConnectionThatEndsMidAnswerSettlesTheCommand(t *testing.T) {
	t.Parallel()

	printer := standHostileWith(t, nil, streamDeadline)

	answered := printer.list(t, "/usb/deep")
	id := printer.takeFrame(t)

	writer := streamOpen(t, printer.client, fmt.Sprintf(
		`{"event":"FILE_INFO","command_id":%d,"data":{"path":"/usb/deep","name":"deep","type":"FOLDER","pad":"`, id))

	for range 3 * int(time.Second/streamStep) / 2 {
		if _, err := io.WriteString(writer, streamPiece); err != nil {
			t.Fatalf("write a piece of the answer: %v", err)
		}

		time.Sleep(streamStep)
	}

	if err := printer.client.UnderlyingConn().Close(); err != nil {
		t.Fatalf("close the printer's end: %v", err)
	}

	err := printer.awaitListing(t, answered).err
	if !errors.Is(err, ErrPrinterWentAway) {
		t.Fatalf("the failure is %v, want the printer going away", err)
	}

	if errors.Is(err, ErrCommandDeadline) {
		t.Errorf("the failure is %v, but the connection ended and the deadline did not", err)
	}
}

// A G-code command ends at its deadline even while a message is arriving.
//
// The pump holds a G-code command until the printer's first word, whoever
// waits for it, so a printer that trickles one message must not be able to
// hold the queue past the deadline.
func TestAMessageOpenAtTheDeadlineDoesNotKeepAGCodeCommand(t *testing.T) {
	t.Parallel()

	printer := standHostileWith(t, nil, streamDeadline)

	answered := printer.start(t)
	printer.takeFrame(t)

	assertEndsAtTheDeadline(t, printer, answered)
}

// A verb marked answersLate ends at its start deadline the same way: the
// printer's first word is its answer, so a trickled message is not one.
func TestAMessageOpenAtTheDeadlineDoesNotKeepAStartPrint(t *testing.T) {
	t.Parallel()

	printer := standHostileTimed(t, nil, streamDeadline, streamDeadline)

	answered := printer.startPrint(t)
	printer.takeFrame(t)

	assertEndsAtTheDeadline(t, printer, answered)
}

// assertEndsAtTheDeadline opens a message the printer never finishes and
// expects the command to fail with its deadline, not to wait out the message.
func assertEndsAtTheDeadline(t *testing.T, printer *hostile, answered chan outcome) {
	t.Helper()

	started := time.Now()

	writer := streamOpen(t, printer.client, `{"event":"INFO","data":{"pad":"`)

	stop := make(chan struct{})
	defer close(stop)

	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(streamStep):
				if _, err := io.WriteString(writer, streamPiece); err != nil {
					return
				}
			}
		}
	}()

	_, err := printer.await(t, answered)
	took := time.Since(started)

	if !errors.Is(err, ErrCommandDeadline) {
		t.Fatalf("the failure is %v, want the command deadline", err)
	}

	if took > 2*streamDeadline {
		t.Errorf("the command ended after %v, want at its deadline of %v", took, streamDeadline)
	}
}
