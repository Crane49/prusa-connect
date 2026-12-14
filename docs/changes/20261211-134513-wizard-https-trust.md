### Fixed
- The setup wizard's encryption step now shows the web app's certificate and key from the configuration file as fixed. One note under the web encryption switch says so, whether the switch is on or off.
- The setup wizard now waits until the browser reaches the new HTTPS address, and says how to trust the certificate or turn HTTPS off. When HTTPS fails to start and the server returns to its earlier address, it shows the server's message.
- The setup wizard's summary now warns before a confirm that moves the web app to HTTPS with a certificate the server made. The encryption page explains how to trust the root certificate and how to turn HTTPS off.
