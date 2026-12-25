package resource

// LinkParent is what a join of this server allowed the server above to do with
// the printers of this one. The grants follow from it, and it stays after they
// are written, because a printer added later needs its own.
type LinkParent struct {
	// Address is the server above as the link dials it. The grants stand only
	// while the link names this address. It is empty when this server joins
	// none and the record only holds grants to take back.
	Address string `json:"address,omitempty"`
	// Access is httpapi.LinkParentView, LinkParentAll or LinkParentSelected.
	Access string `json:"access,omitempty"`
	// Devices are the printers of LinkParentSelected.
	Devices []string `json:"devices,omitempty"`
	// By is the principal who made the last change. It says who decided and
	// gives no right: the core writes the grants with its own authority.
	By string `json:"by"`
	// Node is the name of the server above, which is known only once the link
	// connected. The grants stand only while that server keeps this name.
	Node string `json:"node,omitempty"`
	// Given are the printers whose grant has been written once. None of them
	// gets another one, unless a person names it again, so a printer a person
	// switched off stays off.
	Given []string `json:"given,omitempty"`
	// Left are the grants that have to be taken back and still stand.
	Left []LinkParentGrants `json:"left,omitempty"`
}

// LinkParentGrants are the printers one server may control.
type LinkParentGrants struct {
	Node    string   `json:"node"`
	Devices []string `json:"devices"`
}

// LinkParent returns what the last join recorded, and false when there is no
// record.
func (s *Store) LinkParent() (LinkParent, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	overlay, err := s.readOverlay()
	if err != nil || overlay.LinkParent == nil {
		return LinkParent{}, false, err
	}

	return *overlay.LinkParent, true, nil
}

// RecordLinkParent writes what a join decided and changes no other member of
// the overlay. Nil removes the record.
func (s *Store) RecordLinkParent(parent *LinkParent) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.updateOverlay(func(overlay *overlayFile) error {
		overlay.LinkParent = parent

		return nil
	})
}
