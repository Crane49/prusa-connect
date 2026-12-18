### Fixed
- With an OpenID Connect issuer, `GET /api/v1/auth/accounts` and Settings → People list only the people whose last sign-in was at the issuer in `core.auth.issuer`. Before, a server moved to another issuer still listed everyone who had signed in at the old one, with their role, though they could no longer sign in that way.
