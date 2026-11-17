### Added
- The list of the folders other servers share has a print button on each print file. It prints on the printers under the server sharing the file, and on a printer of this server once an operator gave the Fractal link the operator role on it.
- A server with a `files` block of the Fractal module keeps the state of every printer below it, whatever `shadow.patterns` selects.

### Security
- The Fractal module lists a printer of a server only to a person who may observe that printer, in `GET <mount>/nodes` and `GET <mount>/nodes/{path}`. Before, every person who may view the link read the serial number and the state of every printer the server keeps a copy of.
