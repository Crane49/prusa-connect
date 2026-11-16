### Security
- The Fractal module lists a printer of a server only to a person who may observe that printer, in `GET <mount>/nodes` and `GET <mount>/nodes/{path}`. Before, every person who may view the link read the serial number and the state of every printer the server keeps a copy of.
