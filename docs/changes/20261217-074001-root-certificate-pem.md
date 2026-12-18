### Fixed
- The setup wizard now offers the root certificate for browsers as `prusa-connect-ca.crt` in PEM, which PrusaSlicer takes as its HTTPS CA file. It offered `prusa-connect-ca.cer` in DER, which PrusaSlicer's file dialog hides and which it refused with "Problem with the SSL CA cert".
