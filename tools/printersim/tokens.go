package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/prusa3d/prusa-connect/internal/kernel/atomicfile"
)

// tokenFileMode keeps a saved token readable by its owner alone. The token is
// the printer's credential: whoever holds it connects as that printer.
const tokenFileMode = 0o600

// errBadSerial is a serial that cannot name a file in the state directory.
var errBadSerial = errors.New("the serial cannot name a token file")

// tokenStore keeps the token a printer received at registration, one file per
// serial number, the way a real printer keeps it in its own memory. A printer
// that finds its token there connects at once and is not registered again.
//
// The zero tokenStore keeps nothing: load finds no token and save writes none.
type tokenStore struct {
	dir string
}

// path is the file that holds the token of one serial number.
func (s tokenStore) path(serial string) (string, error) {
	if serial == "" || serial == "." || serial == ".." || strings.ContainsAny(serial, `/\`) {
		return "", fmt.Errorf("%w: %q", errBadSerial, serial)
	}

	return filepath.Join(s.dir, serial+".token"), nil
}

// load returns the saved token of one serial number, or "" when none is saved.
func (s tokenStore) load(serial string) (string, error) {
	if s.dir == "" {
		return "", nil
	}

	path, err := s.path(serial)
	if err != nil {
		return "", err
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("read the saved token: %w", err)
	}

	return strings.TrimSpace(string(data)), nil
}

// save writes the token of one serial number. A crash during the write leaves
// the previous file or the new one, never a part of it.
func (s tokenStore) save(serial, token string) error {
	if s.dir == "" {
		return nil
	}

	path, err := s.path(serial)
	if err != nil {
		return err
	}

	err = atomicfile.Write(path, []byte(token+"\n"), tokenFileMode)
	if err != nil {
		return fmt.Errorf("save the token: %w", err)
	}

	return nil
}
