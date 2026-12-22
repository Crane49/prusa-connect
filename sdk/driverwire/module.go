package driverwire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// Peer is the part of a wirerpc session this package uses. *wirerpc.Conn
// implements it.
type Peer interface {
	Call(ctx context.Context, method wirerpc.Method, params any) (json.RawMessage, error)
	Open() (*wirerpc.Stream, error)
}

// reportTimeout bounds one report the module makes to the host. A host that
// does not answer in that time is not reading, and the report is dropped.
const reportTimeout = 10 * time.Second

// Module runs one driver inside a module process and answers the host's
// driver.* calls with it.
type Module struct {
	host Peer
	log  *slog.Logger

	mu       sync.Mutex
	outbound connectorapi.Outbound
	sessions map[SessionID]*held
	closed   bool
}

// held is one session the module serves, with the last capability epoch it
// told the host. done is closed when the module stops serving it.
type held struct {
	session connectorapi.Session
	epoch   uint64
	done    chan struct{}
}

// fileWatch is a session that reports changes of its own files, as a local
// driver does.
type fileWatch interface {
	FilesChanged() <-chan connectorapi.FileChange
}

// NewModule returns a module that calls the host through host. It serves
// nothing until Use gives it a driver.
func NewModule(host Peer, log *slog.Logger) *Module {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	return &Module{host: host, log: log, sessions: map[SessionID]*held{}}
}

// Use gives the module its driver. The driver must dial, because a printer
// never reaches a module (ADR-20261123-sat rule 4).
func (m *Module) Use(driver connectorapi.Driver) error {
	outbound, ok := driver.(connectorapi.Outbound)
	if !ok {
		return fmt.Errorf("driverwire: %T does not dial: %w", driver, ErrNotSupported)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.outbound = outbound

	return nil
}

// Close ends every session. The module answers no call after it.
func (m *Module) Close() {
	m.mu.Lock()
	m.closed = true
	sessions := m.sessions
	m.sessions = map[SessionID]*held{}
	m.mu.Unlock()

	for _, one := range sessions {
		_ = one.session.Close() // the module is going, and so is its host
	}
}

// Methods are the names Handlers answers, for wirerpc.Info.Serves.
func Methods() []wirerpc.Method {
	return []wirerpc.Method{
		MethodConnect, MethodDo, MethodStorages, MethodList,
		MethodCreateFolder, MethodDeleteFile, MethodDeleteFolder, MethodSend, MethodClose, MethodRename,
		MethodHistory,
	}
}

// Handlers answer the calls the host makes on the module.
func (m *Module) Handlers() wirerpc.Methods {
	return wirerpc.Methods{
		MethodConnect:  m.connect,
		MethodDo:       m.do,
		MethodStorages: m.storages,
		MethodList: onPath(m, func(ctx context.Context, s connectorapi.Session, path string) (any, error) {
			return part[connectorapi.Filesystem](s, func(f connectorapi.Filesystem) (any, error) {
				return f.List(ctx, path)
			})
		}),
		MethodCreateFolder: onManager(m, connectorapi.FileManager.CreateFolder),
		MethodDeleteFile:   onManager(m, connectorapi.FileManager.DeleteFile),
		MethodDeleteFolder: onManager(m, connectorapi.FileManager.DeleteFolder),
		MethodSend:         m.send,
		MethodClose:        m.close,
		MethodRename:       m.rename,
		MethodHistory:      m.history,
	}
}

func (m *Module) connect(ctx context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[ConnectParams](call)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	outbound := m.outbound
	_, taken := m.sessions[params.Session]
	m.mu.Unlock()

	switch {
	case outbound == nil:
		return nil, wireError(ErrNoDriver)
	case taken:
		return nil, &wirerpc.Error{Code: wirerpc.CodeInvalidParams, Message: "the session id is taken"}
	}

	profile := params.Profile
	if profile == nil {
		profile = outbound.Baseline()
	}

	session, err := outbound.Connect(ctx, params.Endpoint, profile)
	if err != nil {
		return nil, wireError(err)
	}

	caps, epoch := session.Capabilities()
	one := &held{session: session, epoch: epoch, done: make(chan struct{})}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = session.Close() // nobody is left to serve it

		return nil, wireError(ErrNoDriver)
	}

	m.sessions[params.Session] = one
	m.mu.Unlock()

	go m.pump(params.Session, one)

	if watch, ok := session.(fileWatch); ok {
		go m.pumpFiles(params.Session, one, watch.FilesChanged())
	}

	return Connected{
		Identity: session.Identity(), Capabilities: caps, Epoch: epoch, Parts: partsOf(session),
	}, nil
}

// pump sends one session's patches to the host until its state channel
// closes, and then tells the host the session ended.
func (m *Module) pump(id SessionID, one *held) {
	states := one.session.State()

	for patch := range states {
		batch := []connectorapi.StatePatch{patch}

	drain:
		for len(batch) < MaxPatches {
			select {
			case more, open := <-states:
				if !open {
					break drain
				}

				batch = append(batch, more)
			default:
				break drain
			}
		}

		m.report(MethodState, StateParams{Session: id, Patches: batch})

		if caps, epoch := one.session.Capabilities(); epoch != one.epoch {
			one.epoch = epoch
			m.report(MethodCapabilities, CapabilitiesParams{Session: id, Capabilities: caps, Epoch: epoch})
		}
	}

	close(one.done)

	m.mu.Lock()
	_, ours := m.sessions[id]
	delete(m.sessions, id)
	m.mu.Unlock()

	// A session the host closed is not reported: the host already knows.
	if ours {
		m.report(MethodEnded, EndedParams{Session: id})
	}
}

// pumpFiles sends one session's file changes to the host until the module
// stops serving the session. A host older than MethodFilesChanged does not
// serve it, so after the first refusal the changes of this session are read
// and dropped, and the refusal is logged once.
func (m *Module) pumpFiles(id SessionID, one *held, changes <-chan connectorapi.FileChange) {
	unserved := false

	for {
		var batch []connectorapi.FileChange

		select {
		case <-one.done:
			return
		case change := <-changes:
			batch = append(batch, change)
		}

	drain:
		for len(batch) < MaxFileChanges {
			select {
			case more := <-changes:
				batch = append(batch, more)
			default:
				break drain
			}
		}

		if !unserved {
			unserved = m.reportFiles(FilesChangedParams{Session: id, Changes: batch})
		}
	}
}

// reportFiles sends one batch of file changes, and reports true when the host
// does not serve MethodFilesChanged.
func (m *Module) reportFiles(params FilesChangedParams) bool {
	ctx, cancel := context.WithTimeout(context.Background(), reportTimeout)
	defer cancel()

	_, err := m.host.Call(ctx, MethodFilesChanged, params)
	if err == nil {
		return false
	}

	if coded, ok := errors.AsType[*wirerpc.Error](err); ok && coded.Code == wirerpc.CodeMethodNotFound {
		m.log.WarnContext(ctx, "driverwire: the host does not take file changes, so this session sends none",
			"method", MethodFilesChanged, "session", params.Session)

		return true
	}

	m.notTaken(ctx, MethodFilesChanged, err)

	return false
}

// report makes one call on the host and logs a failure. A report is never
// retried: the next one carries the newer state.
func (m *Module) report(method wirerpc.Method, params any) {
	ctx, cancel := context.WithTimeout(context.Background(), reportTimeout)
	defer cancel()

	if _, err := m.host.Call(ctx, method, params); err != nil {
		m.notTaken(ctx, method, err)
	}
}

// notTaken logs a report the host did not take. The host closes a session
// before the module stops reporting for it, so a report that races the close
// names a session the host no longer holds. That one is logged only for
// debugging.
func (m *Module) notTaken(ctx context.Context, method wirerpc.Method, err error) {
	level := slog.LevelWarn
	if coded, ok := errors.AsType[*wirerpc.Error](err); ok && coded.Code == CodeNoSession {
		level = slog.LevelDebug
	}

	m.log.Log(ctx, level, "driverwire: the host did not take a report", "method", method, "err", err)
}

func (m *Module) session(id SessionID) (connectorapi.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	one, ok := m.sessions[id]
	if !ok {
		return nil, wireError(ErrNoSession)
	}

	return one.session, nil
}

func (m *Module) do(ctx context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[DoParams](call)
	if err != nil {
		return nil, err
	}

	session, err := m.session(params.Session)
	if err != nil {
		return nil, err
	}

	result, err := session.Do(ctx, params.Command)

	return result, wireError(err)
}

func (m *Module) storages(ctx context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[SessionParams](call)
	if err != nil {
		return nil, err
	}

	session, err := m.session(params.Session)
	if err != nil {
		return nil, err
	}

	return part[connectorapi.Filesystem](session, func(f connectorapi.Filesystem) (any, error) {
		held, listErr := f.Storages(ctx)

		return Storages{Storages: held}, listErr
	})
}

func (m *Module) close(_ context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[SessionParams](call)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	one, ok := m.sessions[params.Session]
	delete(m.sessions, params.Session)
	m.mu.Unlock()

	if !ok {
		return struct{}{}, nil // closing twice is not an error, as the contract says
	}

	return nil, wireError(one.session.Close())
}

func (m *Module) rename(ctx context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[RenameParams](call)
	if err != nil {
		return nil, err
	}

	if len(params.Name) > MaxPathBytes {
		return nil, wireError(ErrTooMany)
	}

	session, err := m.session(params.Session)
	if err != nil {
		return nil, err
	}

	return part[connectorapi.Renamer](session, func(r connectorapi.Renamer) (any, error) {
		return struct{}{}, r.Rename(ctx, params.Name)
	})
}

func (m *Module) history(ctx context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[HistoryParams](call)
	if err != nil {
		return nil, err
	}

	if len(params.After) > MaxPathBytes {
		return nil, wireError(ErrTooMany)
	}

	session, err := m.session(params.Session)
	if err != nil {
		return nil, err
	}

	return part[connectorapi.HistorySource](session, func(h connectorapi.HistorySource) (any, error) {
		page, historyErr := h.History(ctx, params.After)
		if historyErr == nil {
			historyErr = checkHistory(page)
		}

		return page, historyErr
	})
}

func (m *Module) send(ctx context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[SendParams](call)
	if err != nil {
		return nil, err
	}

	session, err := m.session(params.Session)
	if err != nil {
		return nil, err
	}

	return part[connectorapi.Transfers](session, func(t connectorapi.Transfers) (any, error) {
		return nil, t.Send(ctx, connectorapi.Upload{
			Path:    params.Path,
			Content: &remoteContent{host: m.host, upload: params.Upload, size: params.Size},
			Progress: func(p connectorapi.Progress) {
				m.report(MethodProgress, ProgressParams{Upload: params.Upload, Progress: p})
			},
		})
	})
}

// onPath answers a call that names one path on a session.
func onPath(
	m *Module, fn func(ctx context.Context, s connectorapi.Session, path string) (any, error),
) wirerpc.Handler {
	return func(ctx context.Context, call wirerpc.Call) (any, error) {
		params, err := decode[PathParams](call)
		if err != nil {
			return nil, err
		}

		if len(params.Path) > MaxPathBytes {
			return nil, wireError(ErrTooMany)
		}

		session, err := m.session(params.Session)
		if err != nil {
			return nil, err
		}

		return fn(ctx, session, params.Path)
	}
}

// onManager answers one of the FileManager calls.
func onManager(
	m *Module, fn func(connectorapi.FileManager, context.Context, string) error,
) wirerpc.Handler {
	return onPath(m, func(ctx context.Context, s connectorapi.Session, path string) (any, error) {
		return part[connectorapi.FileManager](s, func(f connectorapi.FileManager) (any, error) {
			return nil, fn(f, ctx, path)
		})
	})
}

// part runs fn on the optional part P of a session, and refuses a session
// without it.
func part[P any](s connectorapi.Session, fn func(P) (any, error)) (any, error) {
	has, ok := s.(P)
	if !ok {
		return nil, wireError(ErrNotSupported)
	}

	out, err := fn(has)

	return out, wireError(err)
}

func partsOf(s connectorapi.Session) Parts {
	_, files := s.(connectorapi.Filesystem)
	_, manager := s.(connectorapi.FileManager)
	_, transfers := s.(connectorapi.Transfers)
	_, renames := connectorapi.Renames(s)
	_, histories := connectorapi.Histories(s)

	return Parts{Files: files, Manager: manager, Transfers: transfers, Rename: renames, History: histories}
}

// remoteContent is an upload's bytes, which stay on the host and are read
// over the wire when the driver opens them.
type remoteContent struct {
	host   Peer
	upload uint64
	size   int64
}

func (c *remoteContent) Size() int64 { return c.size }

// Open asks the host for the bytes from offset. They arrive on the call's own
// stream, and the answer that follows them says how many there were.
func (c *remoteContent) Open(ctx context.Context, offset int64) (io.ReadCloser, error) {
	stream, err := c.host.Open()
	if err != nil {
		return nil, fmt.Errorf("driverwire: %s: open a stream: %w", MethodContent, err)
	}

	ctx, cancel := context.WithCancel(ctx)
	answered := make(chan error, 1)

	go func() {
		_, callErr := stream.Call(ctx, MethodContent, ContentParams{Upload: c.upload, Offset: offset})
		if callErr != nil {
			callErr = localError(MethodContent, callErr)
		}

		answered <- callErr
	}()

	return &contentReader{stream: stream, answered: answered, cancel: cancel}, nil
}

// contentReader reads an upload's bytes off one stream. Its end of file waits
// for the host's answer, so a host that failed half way is an error and not a
// short file.
type contentReader struct {
	stream   *wirerpc.Stream
	answered chan error
	cancel   context.CancelFunc
	answer   sync.Once
	failed   error
}

func (r *contentReader) Read(p []byte) (int, error) {
	n, err := r.stream.Read(p)
	if err == io.EOF { //nolint:errorlint // Stream.Read returns io.EOF itself
		r.answer.Do(func() { r.failed = <-r.answered })

		if r.failed != nil {
			return n, r.failed
		}
	}

	return n, err //nolint:wrapcheck // io.Reader's own errors, io.EOF among them
}

func (r *contentReader) Close() error {
	r.cancel()

	return r.stream.Close() //nolint:wrapcheck // the stream's own error
}
