package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"github.com/prusa3d/fractal-link/bridge"
	"github.com/prusa3d/fractal-link/natsbind"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
)

// printersDir is the folder of the module's data directory that holds one
// folder for each printer's node.
const printersDir = "printers"

// ErrNoJoinToken means this server checks a token for every node that joins
// it, and the settings hold none for this printer. The printer has no node
// until an operator writes one.
var ErrNoJoinToken = errors.New(
	"this server checks join tokens and printers.join_credentials holds none for this printer")

// approvePoll is how often the module looks for the waiting join request of a
// printer's node on a server that asks a person first.
const approvePoll = 250 * time.Millisecond

// ErrNoWayToTheServer means the node of this server has not started to
// listen, so a printer's node has no address to join it at yet.
var ErrNoWayToTheServer = errors.New("this server does not listen for the nodes of its printers yet")

// printerNodes runs the Fractal node of each printer of this server. A printer
// does not speak Fractal, so this process speaks it for the printer: one full
// node for each, with its own NATS server, key and data directory, joined to
// the node of the server.
type printerNodes struct {
	cfg Config
	// server is the transport of the node of this server, which the nodes of
	// the printers join.
	server *natsbind.Binding
	log    *slog.Logger
	// life ends when Close runs, and with it every node of a printer.
	life context.Context //nolint:containedctx // the lifetime of the nodes, not of one request.
	end  context.CancelFunc

	mu      sync.Mutex
	running map[string]*printerNode
	// known has every printer the bridge asked a node for or gave one back
	// for, so it also has a printer that is away.
	known map[string]struct{}
}

// printerNode is the running node of one printer.
type printerNode struct {
	binding *natsbind.Binding
	node    *fractalnode.Node
	stop    context.CancelFunc
	done    sync.WaitGroup
}

// newPrinterNodes returns a printerNodes with no node running. The nodes it
// starts later end when ctx ends or Close runs.
func newPrinterNodes(
	ctx context.Context, cfg Config, server *natsbind.Binding, log *slog.Logger,
) *printerNodes {
	life, end := context.WithCancel(ctx)

	return &printerNodes{
		cfg: cfg, server: server, log: log, life: life, end: end,
		running: make(map[string]*printerNode), known: make(map[string]struct{}),
	}
}

// Node returns the node of the printer with this identifier, and starts it
// when it does not run. The identifier is the Node ID of the node.
func (p *printerNodes) Node(ctx context.Context, id string) (bridge.Registrar, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.known[id] = struct{}{}

	if held, ok := p.running[id]; ok {
		return registrar{node: held.node}, nil
	}

	started, err := p.start(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("start the node of printer %s: %w", id, err)
	}

	p.running[id] = started

	return registrar{node: started.node}, nil
}

// Leave stops the node of one printer. The node of the server then finds the
// connection lost, and the servers above mark the printer stale.
func (p *printerNodes) Leave(id string) {
	p.mu.Lock()
	held, ok := p.running[id]
	delete(p.running, id)
	p.known[id] = struct{}{}
	p.mu.Unlock()

	if ok {
		held.close()
	}
}

// Known reports whether id names a printer of this server, whether or not its
// node runs now. The routes use it to tell the node of a printer of this
// server from another server that joined it.
func (p *printerNodes) Known(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	_, known := p.known[id]

	return known
}

// Close stops every node.
func (p *printerNodes) Close() {
	p.end()

	p.mu.Lock()
	held := p.running
	p.running = make(map[string]*printerNode)
	p.mu.Unlock()

	for _, one := range held {
		one.close()
	}
}

// start builds the transport and the node of one printer and runs both.
func (p *printerNodes) start(ctx context.Context, id string) (*printerNode, error) {
	bindingCfg, err := p.cfg.printerBinding(id, p.server.JoinAddress())
	if err != nil {
		return nil, err
	}

	bindingCfg.Logger = p.log.With("printer", id)
	holder := &engine{log: bindingCfg.Logger}

	binding, err := natsbind.New(ctx, bindingCfg, holder)
	if err != nil {
		return nil, fmt.Errorf("build the transport: %w", err)
	}

	node, err := fractalnode.New(fractalnode.Config{
		Binding:   binding,
		Executed:  binding,
		Processed: binding,
		Logger:    bindingCfg.Logger,
		Path:      binding.Path(),
	})
	if err != nil {
		_ = binding.Close() // the start failed, and err says why

		return nil, fmt.Errorf("build the node: %w", err)
	}

	holder.node.Store(node)

	running, stop := context.WithCancel(p.life)
	started := &printerNode{binding: binding, node: node, stop: stop}

	for name, runner := range map[string]func(context.Context) error{
		"the transport": binding.Run,
		"the node":      node.Start,
	} {
		started.done.Go(func() {
			if runErr := runner(running); runErr != nil && running.Err() == nil {
				p.log.ErrorContext(running, "a part of a printer's node stopped",
					"printer", id, "part", name, "error", runErr.Error())
			}
		})
	}

	if p.cfg.Accept != nil && p.cfg.Accept.AskFirst {
		started.done.Go(func() { p.approve(running, id, binding) })
	}

	return started, nil
}

// approve approves the waiting join request of one printer's node, on a
// server that asks a person before it admits a node it has not seen. A person
// admitted the printer to this server already. The request is known by the key
// of that node, so another node that asks under its Node ID keeps waiting.
func (p *printerNodes) approve(ctx context.Context, id string, node *natsbind.Binding) {
	ticker := time.NewTicker(approvePoll)
	defer ticker.Stop()

	said := ""

	for node.Path() == "" {
		for _, waiting := range p.server.Status().Nodes {
			if string(waiting.ID) != id || waiting.Admission != natsbind.AdmissionPending ||
				waiting.Identity != node.Identity() {
				continue
			}

			if err := p.server.Approve(ctx, waiting.ID); err != nil {
				// The request is tried again at every poll, so the log says each
				// error once.
				if said != err.Error() {
					said = err.Error()
					p.log.WarnContext(ctx, "the node of a printer of this server could not be approved",
						"printer", id, "error", said)
				}

				continue
			}

			p.log.InfoContext(ctx, "this server approved the node of its own printer", "printer", id)

			return
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// close stops the goroutines of the node, then the node, then its transport.
func (n *printerNode) close() {
	n.stop()
	n.done.Wait()

	_ = n.node.Close()
	_ = n.binding.Close()
}

// printerBinding returns the configuration of the transport of one printer's
// node. The node accepts nobody below it, keeps its data in its own folder,
// and joins the node of this server. listening is the address the client
// listener of this server got, and empty before it listens.
func (c Config) printerBinding(id, listening string) (natsbind.Config, error) {
	parent, err := c.ownJoinAddress(listening)
	if err != nil {
		return natsbind.Config{}, err
	}

	cfg := natsbind.Config{
		NodeID:           fractal.NodeID(id),
		DataDir:          filepath.Join(c.DataDir, printersDir, id),
		ParentAddr:       parent,
		StreamMaxBytes:   c.StreamMaxBytes,
		MaxPayload:       c.MaxPayload,
		LivenessMultiple: c.LivenessMultiple,
	}

	if err = c.durations(&cfg); err != nil {
		return natsbind.Config{}, err
	}

	// A server that checks tokens checks one for the node of its own printer
	// too, because one verification mode holds for every node that joins a
	// server. The server issues none itself.
	if c.Accept != nil && natsbind.Mode(c.Accept.Verification) == natsbind.ModeJWT {
		token := c.Printers.token(id)
		if token == "" {
			return natsbind.Config{}, fmt.Errorf("%w: %s", ErrNoJoinToken, id)
		}

		cfg.JoinCredential = fractal.JoinCredential(token)
	}

	// The node checks the certificate of this server as any node below does.
	// It serves nobody, so it needs no certificate of its own. A server with
	// no accept block serves no TLS to its printers, so the node asks for none.
	if c.Accept != nil && c.TLS != nil && c.TLS.CertFile != "" {
		cfg.TLS = &natsbind.TLSMaterial{CAFiles: c.TLS.CAFiles}
	}

	return cfg, nil
}

// ownJoinAddress returns the address a printer's node sends its join request
// to. With an accept block it is the advertised host, which the certificate
// names, and the port of the client listener. With none it is listening, the
// loopback address the server got.
func (c Config) ownJoinAddress(listening string) (string, error) {
	if c.Accept == nil {
		if listening == "" {
			return "", ErrNoWayToTheServer
		}

		return listening, nil
	}

	advertised, err := url.Parse(c.Accept.Advertise)
	if err != nil {
		return "", fmt.Errorf("read accept.advertise: %w", err)
	}

	listen := c.Accept.ClientListen
	if listen == "" {
		listen = natsbind.DefaultClientListen
	}

	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("read accept.client_listen: %w", err)
	}

	return net.JoinHostPort(advertised.Hostname(), port), nil
}
