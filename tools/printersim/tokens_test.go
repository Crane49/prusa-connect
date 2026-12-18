package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTokenStore_saveThenLoad(t *testing.T) {
	t.Parallel()

	store := tokenStore{dir: t.TempDir()}

	if err := store.save("BRNO1-0000", "secret"); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := store.load("BRNO1-0000")
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if got != "secret" {
		t.Errorf("load = %q, want %q", got, "secret")
	}

	info, err := os.Stat(filepath.Join(store.dir, "BRNO1-0000.token"))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	if mode := info.Mode().Perm(); mode != tokenFileMode {
		t.Errorf("file mode = %o, want %o", mode, tokenFileMode)
	}
}

func TestTokenStore_loadWithNothingSaved(t *testing.T) {
	t.Parallel()

	got, err := tokenStore{dir: t.TempDir()}.load("BRNO1-0000")
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if got != "" {
		t.Errorf("load = %q, want no token", got)
	}
}

func TestTokenStore_zeroKeepsNothing(t *testing.T) {
	t.Parallel()

	var store tokenStore

	if err := store.save("BRNO1-0000", "secret"); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := store.load("BRNO1-0000")
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if got != "" {
		t.Errorf("load = %q, want no token", got)
	}
}

func TestTokenStore_badSerial(t *testing.T) {
	t.Parallel()

	store := tokenStore{dir: t.TempDir()}

	for _, serial := range []string{"", ".", "..", "a/b", `a\b`} {
		if err := store.save(serial, "secret"); !errors.Is(err, errBadSerial) {
			t.Errorf("save(%q) = %v, want errBadSerial", serial, err)
		}

		if _, err := store.load(serial); !errors.Is(err, errBadSerial) {
			t.Errorf("load(%q) = %v, want errBadSerial", serial, err)
		}
	}
}
