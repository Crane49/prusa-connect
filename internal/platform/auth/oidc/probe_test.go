package oidc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	registeredClient   = "prusa-connect"
	registeredSecret   = "GOCSPX-right"
	registeredRedirect = "http://localhost:8080/api/v1/auth/callback"
)

// strictIssuer behaves the way a provider that registered one confidential
// client does: the token endpoint authenticates the client before it reads
// the code, and the authorization endpoint refuses an address it does not
// know with a page of its own.
func strictIssuer(t *testing.T, tokenStatus int) *httptest.Server {
	t.Helper()

	var server *httptest.Server

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case discoveryPath:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(document(server.URL, nil))
		case "/oauth/token":
			w.Header().Set("Content-Type", "application/json")

			if tokenStatus != 0 {
				w.WriteHeader(tokenStatus)

				return
			}

			user, password, ok := r.BasicAuth()

			switch {
			case !ok:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_request","error_description":"client_secret is missing."}`))
			case user != registeredClient || password != registeredSecret:
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"Invalid client credentials"}`))
			default:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Code not valid"}`))
			}
		case "/authorize":
			query := r.URL.Query()
			if query.Get("client_id") == "unknown-client" {
				// Google refuses an unknown client by sending the browser to
				// its own error page.
				http.Redirect(w, r, server.URL+"/signin/oauth/error?authError=Cg9pbnZhbGlk", http.StatusFound)

				return
			}

			if query.Get("client_id") != registeredClient || query.Get("redirect_uri") != registeredRedirect {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte("<html><head><title>Invalid parameter: redirect_uri</title></head></html>"))

				return
			}

			http.Redirect(w, r, server.URL+"/login", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))

	t.Cleanup(server.Close)

	return server
}

func probeClient(t *testing.T, server *httptest.Server, secret, redirect string) *Client {
	t.Helper()

	client, err := New(t.Context(), Config{
		Issuer:       server.URL,
		ClientID:     registeredClient,
		ClientSecret: secret,
		RedirectURI:  redirect,
		HTTPClient:   server.Client(),
	})
	require.NoError(t, err)

	return client
}

// The token endpoint authenticates the client before it reads the code, so a
// code nobody issued tells a taken secret from a refused one.
func TestProbeClientTellsATakenSecretFromARefusedOne(t *testing.T) {
	t.Parallel()

	server := strictIssuer(t, 0)

	cases := map[string]struct {
		secret  string
		verdict Verdict
		detail  string
	}{
		"the registered secret": {registeredSecret, VerdictPassed, "invalid_grant"},
		"a wrong secret":        {"GOCSPX-wrong", VerdictFailed, "invalid_client"},
		"no secret at all":      {"", VerdictFailed, "client_secret is missing"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			found := probeClient(t, server, tc.secret, registeredRedirect).ProbeClient(t.Context())
			require.Equal(t, tc.verdict, found.Verdict, found.Detail)
			require.Contains(t, found.Detail, tc.detail)
		})
	}
}

// An answer that is neither a refused code nor a refused client is reported
// as such, not passed and not failed.
func TestProbeClientCannotReadAnIssuerThatFails(t *testing.T) {
	t.Parallel()

	found := probeClient(t, strictIssuer(t, http.StatusInternalServerError), registeredSecret, registeredRedirect).
		ProbeClient(t.Context())
	require.Equal(t, VerdictUnknown, found.Verdict)
	require.Contains(t, found.Detail, "status 500")
}

// An issuer sends a browser on to sign in only for an address it registered,
// and refuses any other with a page that names the problem.
func TestProbeRedirectTellsARegisteredAddressFromAnother(t *testing.T) {
	t.Parallel()

	server := strictIssuer(t, 0)

	found := probeClient(t, server, registeredSecret, registeredRedirect).ProbeRedirect(t.Context())
	require.Equal(t, VerdictPassed, found.Verdict, found.Detail)

	found = probeClient(t, server, registeredSecret, "http://elsewhere:8080/api/v1/auth/callback").
		ProbeRedirect(t.Context())
	require.Equal(t, VerdictFailed, found.Verdict)
	require.Equal(t, "status 400: Invalid parameter: redirect_uri", found.Detail)
}

// An issuer that refuses by sending the browser to its own error page fails
// the probe, though it answered with a redirect.
func TestProbeRedirectReadsARedirectToAnErrorPage(t *testing.T) {
	t.Parallel()

	server := strictIssuer(t, 0)

	client, err := New(t.Context(), Config{
		Issuer:      server.URL,
		ClientID:    "unknown-client",
		RedirectURI: registeredRedirect,
		HTTPClient:  server.Client(),
	})
	require.NoError(t, err)

	found := client.ProbeRedirect(t.Context())
	require.Equal(t, VerdictFailed, found.Verdict)
	require.Contains(t, found.Detail, "/signin/oauth/error")
}

// entraIssuer behaves the way Microsoft Entra ID does. Its token endpoint
// refuses a code it cannot parse before it checks the client, and checks the
// client of a client credentials grant before the resource. Its authorization
// endpoint shows the sign-in page for any redirect address, and only a silent
// sign-in tells a registered address from another. A grantStatus or
// silentStatus that is not 0 replaces the answer to a client credentials grant
// with a taken secret, or to a silent sign-in.
func entraIssuer(t *testing.T, grantStatus, silentStatus int) *httptest.Server {
	t.Helper()

	var server *httptest.Server

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Ms-Ests-Server", "2.1.25798.6 - SEC ProdSlices")

		switch r.URL.Path {
		case discoveryPath:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(document(server.URL, nil))
		case "/oauth/token":
			w.Header().Set("Content-Type", "application/json")

			user, password, _ := r.BasicAuth()

			switch {
			case r.PostFormValue("grant_type") == "authorization_code":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":` +
					`"AADSTS9002313: Invalid request. Request is malformed or invalid.","error_codes":[9002313]}`))
			case password == "":
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":` +
					`"AADSTS7000216: 'client_assertion', 'client_secret' or 'request' is required."}`))
			case user != registeredClient || password != registeredSecret:
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":` +
					`"AADSTS7000215: Invalid client secret provided."}`))
			case grantStatus == http.StatusOK:
				_, _ = w.Write([]byte(`{"access_token":"` + issuedToken + `","token_type":"Bearer"}`))
			case grantStatus != 0:
				w.WriteHeader(grantStatus)
			default:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_resource","error_description":` +
					`"AADSTS500011: The resource principal named api://prusa-connect-probe was not found."}`))
			}
		case "/authorize":
			query := r.URL.Query()
			back := entraRegistered[query.Get("redirect_uri")]

			switch {
			case query.Get("prompt") != "none":
			case silentStatus == http.StatusFound:
				http.Redirect(w, r, server.URL+"/login", http.StatusFound)

				return
			case silentStatus == http.StatusSeeOther:
				http.Redirect(w, r, server.URL+"/error?code=50011", http.StatusSeeOther)

				return
			case silentStatus != 0:
				w.WriteHeader(silentStatus)

				return
			case query.Get("client_id") == registeredClient && back != "":
				http.Redirect(w, r, back+"?error=login_required", http.StatusFound)

				return
			}

			_, _ = w.Write([]byte("<html><head><title>Sign in to your account</title></head></html>"))
		default:
			http.NotFound(w, r)
		}
	}))

	t.Cleanup(server.Close)

	return server
}

// entraRegistered maps each address entraIssuer takes to the form it sends the
// browser back to. Entra lowercases the host and drops a default port.
var entraRegistered = map[string]string{
	registeredRedirect:                                 registeredRedirect,
	"http://LocalHost:8080/api/v1/auth/callback":       registeredRedirect,
	"https://connect.example:443/api/v1/auth/callback": "https://connect.example/api/v1/auth/callback",
}

// issuedToken is the access token entraIssuer issues when it is told to.
const issuedToken = "eyJ0eXAiOiJKV1QiLCJhbGciOiJSUzI1NiJ9.not-for-a-probe"

// Entra refuses a made-up code before it checks the client, so the probe asks
// it for a client credentials token instead. A taken secret is then refused
// for the resource it names, and a wrong one as the client.
func TestProbeClientChecksAnEntraSecretWithAClientGrant(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		secret      string
		grantStatus int
		verdict     Verdict
		detail      string
	}{
		"the registered secret":    {registeredSecret, 0, VerdictPassed, "AADSTS500011"},
		"a wrong secret":           {"wrong", 0, VerdictFailed, "AADSTS7000215"},
		"no secret at all":         {"", 0, VerdictUnknown, "AADSTS9002313"},
		"a token for the resource": {registeredSecret, http.StatusOK, VerdictPassed, "took the client id and secret"},
		"a failing grant":          {registeredSecret, http.StatusInternalServerError, VerdictUnknown, "status 500"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			found := probeClient(t, entraIssuer(t, tc.grantStatus, 0), tc.secret, registeredRedirect).
				ProbeClient(t.Context())
			require.Equal(t, tc.verdict, found.Verdict, found.Detail)
			require.Contains(t, found.Detail, tc.detail)
			require.NotContains(t, found.Detail, issuedToken)
		})
	}
}

// Entra shows its sign-in page for any redirect address. A silent sign-in
// sends the browser back to a registered address only.
func TestProbeRedirectAsksEntraForASilentSignIn(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		client       string
		redirect     string
		silentStatus int
		verdict      Verdict
		detail       string
	}{
		"a registered address": {registeredClient, registeredRedirect, 0, VerdictPassed, "sends the browser back"},
		"a registered address with an upper-case host": {
			registeredClient, "http://LocalHost:8080/api/v1/auth/callback", 0, VerdictPassed, "sends the browser back",
		},
		"a registered address with the default port": {
			registeredClient,
			"https://connect.example:443/api/v1/auth/callback",
			0,
			VerdictPassed,
			"sends the browser back",
		},
		"another address": {
			registeredClient, "http://localhost:8080/api/v1/auth/elsewhere", 0,
			VerdictFailed, "http://localhost:8080/api/v1/auth/elsewhere",
		},
		"an unknown client": {"unknown-client", registeredRedirect, 0, VerdictFailed, "is not registered"},
		"an error page":     {registeredClient, registeredRedirect, http.StatusSeeOther, VerdictFailed, "/error"},
		"a redirect elsewhere": {
			registeredClient, registeredRedirect, http.StatusFound, VerdictUnknown, "/login",
		},
		"a silent sign-in the issuer fails on": {
			registeredClient, registeredRedirect, http.StatusInternalServerError, VerdictUnknown, "status 500",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			server := entraIssuer(t, 0, tc.silentStatus)

			client, err := New(t.Context(), Config{
				Issuer:       server.URL,
				ClientID:     tc.client,
				ClientSecret: registeredSecret,
				RedirectURI:  tc.redirect,
				HTTPClient:   server.Client(),
			})
			require.NoError(t, err)

			found := client.ProbeRedirect(t.Context())
			require.Equal(t, tc.verdict, found.Verdict, found.Detail)
			require.Contains(t, found.Detail, tc.detail)
		})
	}
}

// A provider that answers with its own page and is not Entra passes, and is
// never asked for a silent sign-in.
func TestProbeRedirectAsksOnlyEntraForASilentSignIn(t *testing.T) {
	t.Parallel()

	var silent atomic.Int32

	var server *httptest.Server

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case discoveryPath:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(document(server.URL, nil))
		case "/authorize":
			if r.URL.Query().Get("prompt") == "none" {
				silent.Add(1)
			}

			_, _ = w.Write([]byte("<html><head><title>Sign in</title></head></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	found := probeClient(t, server, registeredSecret, registeredRedirect).ProbeRedirect(t.Context())
	require.Equal(t, VerdictPassed, found.Verdict, found.Detail)
	require.Equal(t, "the issuer answered with a page", found.Detail)
	require.Zero(t, silent.Load())
}

// A request the probe cannot build never reaches the issuer, so its verdict
// is unknown and not failed.
func TestProbeRedirectCannotJudgeARequestItCannotBuild(t *testing.T) {
	t.Parallel()

	client := probeClient(t, strictIssuer(t, 0), registeredSecret, registeredRedirect)
	client.meta.AuthorizationEndpoint = "http://[::1"

	found := client.ProbeRedirect(t.Context())
	require.Equal(t, VerdictUnknown, found.Verdict, found.Detail)
}
