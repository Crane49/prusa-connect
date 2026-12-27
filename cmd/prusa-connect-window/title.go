package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// title is the name of this program, and of a server nobody gave a name.
const title = "Prusa Connect"

// serverName asks the server for the name every page of the app carries in its
// title. It is a setting, and the server tells it without a sign-in.
func serverName(ctx context.Context, client *http.Client, address string) string {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"api/v1/ui", http.NoBody)
	if err != nil {
		return title
	}

	response, err := client.Do(request)
	if err != nil {
		return title
	}
	defer func() { _ = response.Body.Close() }() // the body is only read.

	var settings struct {
		Title string `json:"title"`
	}

	err = json.NewDecoder(io.LimitReader(response.Body, healthLimit)).Decode(&settings)
	if err != nil || settings.Title == "" {
		return title
	}

	return settings.Title
}

// isAppTitle tells the window of the web app from the other windows of the
// browser. The page has the name of this program until the app has read the
// name of the server. An ordinary browser window can show the app too, and its
// title ends in the browser's name.
func isAppTitle(text, server string) bool {
	return (strings.Contains(text, server) || text == title) &&
		!strings.HasSuffix(text, "Edge") && !strings.HasSuffix(text, "Google Chrome")
}
