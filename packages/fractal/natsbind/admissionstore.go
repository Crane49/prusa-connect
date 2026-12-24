package natsbind

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/join"
)

// admissionStore keeps the revoked admissions in a file of their own. The core
// clears the data directory when this server leaves its network and keeps that
// file, so a server that was revoked is not admitted again
// (ADR-20261222-34r rule 20). The other admissions go with the place this
// server had: a server with an admitted one below cannot join another.
type admissionStore struct {
	admitted *join.FileAdmissionStore
	revoked  *join.FileAdmissionStore
}

func newAdmissionStore(dataDir string) admissionStore {
	return admissionStore{
		admitted: join.NewFileAdmissionStore(filepath.Join(dataDir, admissionFile)),
		revoked:  join.NewFileAdmissionStore(filepath.Join(dataDir, revocationFile)),
	}
}

// LoadAdmissions returns the records of both files. A Node ID in both is
// revoked. A revocation that only the admissions file holds is copied to the
// other one, because a release without that file wrote it there.
func (s admissionStore) LoadAdmissions(ctx context.Context) ([]join.Admission, error) {
	out, err := s.revoked.LoadAdmissions(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the revocations: %w", err)
	}
	held := map[fractal.NodeID]bool{}
	for _, a := range out {
		held[a.NodeID] = true
	}
	admitted, err := s.admitted.LoadAdmissions(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range admitted {
		if held[a.NodeID] {
			continue
		}
		if a.Revoked {
			if err = s.revoked.SaveAdmission(ctx, a); err != nil {
				return nil, fmt.Errorf("keep the revocation of %s: %w", a.NodeID, err)
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// SaveAdmission writes one record. The record of a revoked node goes to the
// file of revocations first, and to the admissions file too, which a release
// without the first file reads.
func (s admissionStore) SaveAdmission(ctx context.Context, a join.Admission) error {
	if a.Revoked {
		if err := s.revoked.SaveAdmission(ctx, a); err != nil {
			return fmt.Errorf("write the revocation: %w", err)
		}
	}
	return s.admitted.SaveAdmission(ctx, a)
}
