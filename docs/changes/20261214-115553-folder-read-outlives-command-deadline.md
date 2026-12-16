### Fixed
- A large folder on a printer's USB stick no longer fails at 60 seconds while the printer is still sending its listing.
- A folder read that runs out of time now says the printer did not finish reading it and may be asked again. A read may take up to ten minutes.
- [sdk] A module that reads a folder whose read ran out of time now gets `deviceapi.ErrListingUnfinished` and may ask again.
