package authz

import (
	"context"
	"database/sql"
	"errors"

	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
)

// heldOperatorGrantSQL finds any device a node principal holds operator on
// through a grant written for it, across the whole graph and not only what
// the caller administers.
const heldOperatorGrantSQL = `SELECT 1 FROM authz_tuple
	WHERE object_type = 'device' AND relation = 'operator'
	  AND subject_type = ? AND subject_id = ? AND subject_relation = ''
	LIMIT 1`

// SetNodeControl lets the server above, named by a node principal, control one
// printer, or stops it, in one transaction. On writes operator on the
// printer and viewer on the storage resource kind, which a print sent from
// above reads its file through. Off withdraws the operator, and the storage
// viewer only once the node holds operator on no printer at all.
//
// The caller must administer the printer, and the operator grant is decided
// as WriteGrant and WithdrawGrant decide it. The storage grant follows from
// the printer grants, so it is decided here from every printer of the graph
// and never from what the caller can see.
func (s *Store) SetNodeControl(ctx context.Context, who Subject, device string, node Subject, on bool) error {
	object, err := NewObject(TypeDevice, device)
	if err != nil {
		return err
	}

	if node.typ != TypeNode || node.rel != "" {
		return invalidSubject.New("control from above is granted to a node").With(paramSubject(node))
	}

	operator, err := NewTuple(object, RelOperator, node)
	if err != nil {
		return err
	}

	kind, err := NewObject(TypeResourceKind, ref.KindStorage.String())
	if err != nil {
		return err
	}

	storage, err := NewTuple(kind, RelViewer, node)
	if err != nil {
		return err
	}

	if err = requireAdministering(ctx, object); err != nil {
		return err
	}

	change := grantWritten
	if !on {
		change = grantWithdrawn
	}

	return s.mutate(ctx, func(ctx context.Context, tx *sql.Tx, moved *scope) (int64, error) {
		if refused := s.authorize(ctx, tx, who, operator, change); refused != nil {
			return 0, refused
		}

		moved.moved(object)
		moved.moved(kind)

		if on {
			return s.execTuples(ctx, tx, insertTupleSQL, operator, storage)
		}

		changed, failed := s.execTuples(ctx, tx, deleteTupleSQL, operator)
		if failed != nil {
			return 0, failed
		}

		held, failed := s.holdsOperatorGrant(ctx, tx, node)
		if failed != nil || held {
			return changed, failed
		}

		removed, failed := s.execTuples(ctx, tx, deleteTupleSQL, storage)

		return changed + removed, failed
	})
}

// execTuples runs one insert or delete for each tuple and counts the rows it
// changed.
func (s *Store) execTuples(ctx context.Context, tx *sql.Tx, query string, tuples ...Tuple) (int64, error) {
	var changed int64

	for _, tuple := range tuples {
		result, err := tx.ExecContext(ctx, s.q(query), tupleArgs(tuple)...)
		if err != nil {
			return 0, storeFailure("write a node control grant", err)
		}

		rows, err := result.RowsAffected()
		if err != nil {
			return 0, storeFailure("count node control grants", err)
		}

		changed += rows
	}

	return changed, nil
}

// holdsOperatorGrant reports whether a grant gives the node operator on any
// printer.
func (s *Store) holdsOperatorGrant(ctx context.Context, tx *sql.Tx, node Subject) (bool, error) {
	var one int

	err := tx.QueryRowContext(ctx, s.q(heldOperatorGrantSQL), node.typ.String(), node.id).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, storeFailure("read the operator grants of a node", err)
	}
}
