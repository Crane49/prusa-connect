### Fixed
- The setup wizard's provider test no longer passes a wrong client secret for Microsoft Entra ID. It now asks Entra for a client credentials token for a resource that does not exist, which Entra answers only after it checks the secret.
- The setup wizard's provider test no longer passes a redirect address that Microsoft Entra ID has not registered. It now asks Entra for a silent sign-in, which sends the browser back only to a registered address.
