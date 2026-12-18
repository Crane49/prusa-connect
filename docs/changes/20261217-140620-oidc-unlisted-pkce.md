### Fixed
- Microsoft Entra ID works as the OpenID Connect issuer when `core.auth.client_secret` is set. A provider whose discovery document does not list its PKCE methods needs a client secret, and without one it is refused with a message that names the secret.
