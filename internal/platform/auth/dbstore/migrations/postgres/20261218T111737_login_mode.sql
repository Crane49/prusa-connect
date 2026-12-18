-- The login the server last started with: local for its own accounts or for
-- none, issuer for an OpenID Connect provider. The first start with an issuer
-- after a local one ends what the local accounts could still sign in with,
-- and this row is how that start knows it is the first. One row; the CHECK
-- keeps the table to it. No row is a server that never recorded one, and the
-- next start with an issuer treats that as a switch.
CREATE TABLE auth_login_mode (
    slot INTEGER NOT NULL PRIMARY KEY CHECK (slot = 1),
    mode TEXT NOT NULL
);
