### Security
- In printer connector mode `token` and `both`, a printer that already has a token and registers again gets a new code, which an operator approves. Before, a caller that knew a printer's fingerprint, shown as `unit_uid` by `GET /api/v1/devices`, could collect that printer's token from `/p/register`.

### Fixed
- A printer whose registration code ran out after 24 hours can register again. Before, `POST /p/register` answered 500 for that printer until the server restarted.
