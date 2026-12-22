package files

import fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"

// EntriesOf counts the entries of every listing of a tree.
func EntriesOf(tree *PrinterTree) int {
	count := 0

	for _, data := range tree.listings {
		listing, err := fractalfiles.DecodeListing(data)
		if err != nil {
			return -1
		}

		count += len(listing.Entries)
	}

	return count
}
