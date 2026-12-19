package connectorapi

// ShipsProfiles is the half of a driver that ships capability profiles for the
// machines it reaches.
//
// A profile says which of a driver's verbs one model offers on a range of its
// firmware. A device none of a driver's profiles covers is resolved from the
// baseline alone, and the host reports it as a device no profile covered. A
// driver in the core supplies its profiles through the host's own type; a
// driver in another module cannot import that type, so it hands over a file.
//
// The file is the host's profile format: a JSON document with `schema`,
// `generated_by` and `profiles`, each profile carrying `model`, `firmware` with
// `from` and an optional `to`, and `capabilities`. The host reads it with the
// loader and the checks its own profile file passes, so an unknown key, a
// retired verb, two profiles over one firmware or a model another profile
// already answers to is refused, and the connector does not mount.
//
// A profile can narrow the baseline and never widen it: a verb a profile names
// that the baseline does not hold is not offered.
//
// It is optional. A driver that does not implement it ships no profiles, and
// its whole baseline stands for every device.
type ShipsProfiles interface {
	// ProfileFile is the bytes of the driver's profile file, usually embedded
	// in its module with go:embed. It is called once, when the connector is
	// mounted.
	ProfileFile() []byte
}
