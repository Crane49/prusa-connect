package connectorapi

import "context"

// Renamer is an optional interface of a Session whose device keeps its own
// name, such as a printer that another server holds (ADR-20261219-5m2 rule
// 17). The host sends a rename to it, and shows the name the device then
// reports in its state. A host reaches it with Renames.
type Renamer interface {
	// Rename gives the device a new name. A device that refuses the name
	// answers with a fault.
	Rename(ctx context.Context, name string) error
}

// Renames returns the Renamer of a session. It reports false for a session
// whose device takes its name from this server.
func Renames(s Session) (Renamer, bool) {
	renamer, ok := s.(Renamer)

	return renamer, ok
}
