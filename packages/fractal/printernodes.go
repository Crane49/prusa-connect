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

	"github.com/prusa3d/fractal-link/bridge"
	"github.com/prusa3d/fractal-link/natsbind"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
)

// printersDir is the folder of the module's data directory that holds one
// folder for each printer's node.
const printersDir = "printers"

// ErrNoWayToTheServer means the settings name no address a printer's node can
// join the node of this server at.
var ErrNoWayToTheServer = errors.New("the settings have no accept block, so a printer's node has nowhere to join")

// printerNodes runs the Fractal node of each printer of this server. A printer
// does not speak Fractal, so this process speaks it for the printer: one full
// node for each, with its own NATS server, key and data directory, joined to
// the node of the server.
type printerNodes struct {
	cfg Config
	log *slog.Logger
	// life ends when Close runs, and with it every node of a printer.
	life context.Context //nolint:containedctx // the lifetime of the nodes, not of one request.
	end  context.CancelFunc

	mu      sync.Mutex
	running map[string]*printerNode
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
func newPrinterNodes(ctx context.Context, cfg Config, log *slog.Logger) *printerNodes {
	life, end := context.WithCancel(ctx)

	return &printerNodes{cfg: cfg, log: log, life: life, end: end, running: make(map[string]*printerNode)}
}

// Node returns the node of the printer with this identifier, and starts it
// when it does not run. The identifier is the Node ID of the node.
func (p *printerNodes) Node(ctx context.Context, id string) (bridge.Registrar, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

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
	p.mu.Unlock()

	if ok {
		held.close()
	}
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
	bindingCfg, err := p.cfg.printerBinding(id)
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

	return started, nil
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
// and joins the node of this server at the address this server advertises.
func (c Config) printerBinding(id string) (natsbind.Config, error) {
	parent, err := c.ownJoinAddress()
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

	// The node checks the certificate of this server as any node below does.
	// It serves nobody, so it needs no certificate of its own.
	if c.TLS != nil && c.TLS.CertFile != "" {
		cfg.TLS = &natsbind.TLSMaterial{CAFiles: c.TLS.CAFiles}
	}

	return cfg, nil
}

// ownJoinAddress returns the address a node below reaches the join endpoint of
// this server at: the host this server advertises and the port of its client
// listener. The certificate of this server names the advertised host, so a
// printer's node dials that host and not the loopback address.
func (c Config) ownJoinAddress() (string, error) {
	if c.Accept == nil {
		return "", ErrNoWayToTheServer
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
