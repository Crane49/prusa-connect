package resourcehost

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/config/install"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// handlerChild is a module process reduced to its routes: the host's call
// crosses JSON both ways, as on the wire, and reaches an ordinary
// http.Handler through routesapi.Serve.
type handlerChild struct {
	serve wirerpc.Handler
}

func (c handlerChild) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}

	answer, err := c.serve(ctx, wirerpc.Call{Method: wirerpc.Method(method), Params: raw})
	if err != nil {
		return nil, err
	}

	return json.Marshal(answer)
}

// mountedModule serves handler through the host's HTTP mount, over a real
// socket so the server's own framing is what the test reads.
func mountedModule(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()

	host := &Host{cfg: Config{Logger: slog.New(slog.DiscardHandler)}, running: map[ref.Ref]*instance{}}
	declared := declaredAs(t, ref.KindSink, "queue", "com.github.acme.queue/queue", install.RuntimeService)
	superviseOnHost(t, host, declared, handlerChild{serve: routesapi.Serve(handler)})

	server := httptest.NewServer(&moduleHandler{host: host, instance: declared.Ref})
	t.Cleanup(server.Close)

	return server
}

// fetchRaw asks without the client's own decompression, so the body is the
// bytes on the wire.
func fetchRaw(t *testing.T, url, acceptEncoding string) (*http.Response, []byte) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)

	if acceptEncoding != "" {
		request.Header.Set("Accept-Encoding", acceptEncoding)
	}

	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}

	response, err := client.Do(request)
	require.NoError(t, err)

	defer func() { require.NoError(t, response.Body.Close()) }()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)

	return response, body
}

// listing is a module answer large enough to be worth compressing.
//
//nolint:gochecknoglobals // a fixed fixture the tests below only read.
var listing = []byte(`{"items":[` + strings.Repeat(`{"printer":"core-one","state":"idle"},`, 2000) + `{}]}`)

// negotiating compresses its answer when the caller accepts gzip. It also
// writes a Content-Length for the uncompressed body, a mistake the host must
// not relay.
func negotiating(t *testing.T) http.Handler {
	t.Helper()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Vary", "Accept-Encoding")
		w.Header().Set("Content-Length", strconv.Itoa(len(listing)))

		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			_, _ = w.Write(listing)

			return
		}

		w.Header().Set("Content-Encoding", "gzip")

		compressed := gzip.NewWriter(w)
		if _, err := compressed.Write(listing); err != nil {
			t.Errorf("compress the answer: %v", err)
		}

		if err := compressed.Close(); err != nil {
			t.Errorf("finish the compressed answer: %v", err)
		}
	})
}

// A module that compresses its answer reaches a client that accepts gzip
// with the bytes it wrote, labelled and counted as those bytes.
func TestAModuleCompressesItsAnswerForAClientThatAcceptsGzip(t *testing.T) {
	t.Parallel()

	server := mountedModule(t, negotiating(t))

	response, body := fetchRaw(t, server.URL+"/queue", "gzip, br")

	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "gzip", response.Header.Get("Content-Encoding"))
	require.Equal(t, "Accept-Encoding", response.Header.Get("Vary"))
	require.Less(t, len(body), len(listing), "the answer was not compressed")

	// The length is the host server's count of the compressed bytes, or
	// absent under chunking. Never the module's count of the uncompressed
	// body.
	if response.ContentLength >= 0 {
		require.Equal(t, int64(len(body)), response.ContentLength)
	}

	// Compressed once: one gunzip gives the module's body back.
	reader, err := gzip.NewReader(bytes.NewReader(body))
	require.NoError(t, err)

	plain, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.Equal(t, listing, plain)
}

// A client that does not accept gzip is answered in plain bytes, and the
// answer still says it varies by Accept-Encoding.
func TestAModuleAnswersPlainToAClientThatDoesNotAcceptGzip(t *testing.T) {
	t.Parallel()

	server := mountedModule(t, negotiating(t))

	response, body := fetchRaw(t, server.URL+"/queue", "")

	require.Empty(t, response.Header.Get("Content-Encoding"))
	require.Equal(t, "Accept-Encoding", response.Header.Get("Vary"))
	require.Equal(t, listing, body)
}

// A module that never compresses is answered as it wrote, whatever the
// client accepts: the host compresses nothing itself.
func TestTheHostCompressesNoAnswerItself(t *testing.T) {
	t.Parallel()

	server := mountedModule(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(listing)
	}))

	response, body := fetchRaw(t, server.URL+"/queue", "gzip")

	require.Empty(t, response.Header.Get("Content-Encoding"))
	require.Empty(t, response.Header.Get("Vary"))
	require.Equal(t, listing, body)
}
