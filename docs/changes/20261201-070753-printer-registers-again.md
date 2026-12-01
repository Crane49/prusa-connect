### Fixed
- A printer whose registration code ran out after 24 hours can register again. Before, `POST /p/register` answered 500 for that printer until the server restarted.
