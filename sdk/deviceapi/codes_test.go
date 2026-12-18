package deviceapi

import "testing"

func TestEveryCodedRefusalHasItsOwnCode(t *testing.T) {
	t.Parallel()

	seen := make(map[int]error, len(codedRefusals))

	for _, known := range codedRefusals {
		if other, taken := seen[known.code]; taken {
			t.Errorf("code %d is both %v and %v", known.code, other, known.sentinel)
		}

		seen[known.code] = known.sentinel
	}
}
