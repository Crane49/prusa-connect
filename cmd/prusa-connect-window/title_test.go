package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOnlyTheWindowOfTheAppIsTakenForIt(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{
		"Prusa Connect":                 true,
		"Printers – Workshop":           true,
		"Workshop":                      true,
		"Workshop - Google Chrome":      false,
		"":                              false,
		"localhost:8471/":               false,
		"Beaconarr":                     false,
		"Prusa Connect - Google Chrome": false,
		// Edge writes a zero-width space after "Microsoft".
		"Prusa Connect - Personal - Microsoft\u200b Edge": false,
	} {
		if got := isAppTitle(text, "Workshop"); got != want {
			t.Errorf("isAppTitle(%q) is %t, want %t", text, got, want)
		}
	}
}

func TestTheServerTellsItsName(t *testing.T) {
	t.Parallel()

	for body, want := range map[string]string{
		`{"title":"Workshop"}`: "Workshop",
		`{}`:                   title,
		`not JSON`:             title,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/ui" {
				http.NotFound(w, r)

				return
			}
			_, _ = w.Write([]byte(body)) // a failed write fails the test at the client.
		}))

		if got := serverName(t.Context(), probeClient(), server.URL+"/"); got != want {
			t.Errorf("the answer %s gives %q, want %q", body, got, want)
		}

		server.Close()
	}
}
