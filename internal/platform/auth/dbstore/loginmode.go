package dbstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	selectLoginModeSQL = `SELECT mode FROM auth_login_mode WHERE slot = 1`

	writeLoginModeSQL = `INSERT INTO auth_login_mode (slot, mode) VALUES (1, ?)
		ON CONFLICT (slot) DO UPDATE SET mode = excluded.mode`
)

// LoginMode is the login the server last started with, kept in the host's
// database beside the credentials it decides about.
type LoginMode struct {
	db     *sql.DB
	engine Engine
}

// NewLoginMode returns the login mode over an open handle.
func NewLoginMode(db *sql.DB, engine Engine) (*LoginMode, error) {
	if db == nil {
		return nil, errors.New("dbstore: the login mode needs an open database handle")
	}

	if err := checkEngine(engine); err != nil {
		return nil, err
	}

	return &LoginMode{db: db, engine: engine}, nil
}

// Get returns the mode the last start wrote, and empty when none wrote one.
func (m *LoginMode) Get(ctx context.Context) (string, error) {
	var mode string

	err := m.db.QueryRowContext(ctx, m.engine.Q(selectLoginModeSQL)).Scan(&mode)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("read the login mode: %w", err)
	}

	return mode, nil
}

// Set writes the mode of this start.
func (m *LoginMode) Set(ctx context.Context, mode string) error {
	if _, err := m.db.ExecContext(ctx, m.engine.Q(writeLoginModeSQL), mode); err != nil {
		return fmt.Errorf("write the login mode: %w", err)
	}

	return nil
}
