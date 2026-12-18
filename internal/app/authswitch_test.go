package app

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/config"
	"github.com/prusa3d/prusa-connect/internal/app/resource"
	"github.com/prusa3d/prusa-connect/internal/platform/auth"
	"github.com/prusa3d/prusa-connect/internal/platform/auth/dbstore"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
)

// switchHost is a host database whose server ran local accounts, with the
// first administrator set up and logged in once.
type switchHost struct {
	host      hostStore
	local     identity
	store     *dbstore.Credentials
	pairings  *dbstore.Pairings
	verifier  *auth.Verifier
	session   auth.Token
	startedAt time.Time
}

func newSwitchHost(t *testing.T) switchHost {
	t.Helper()

	host := testHost(t)

	local, err := buildIdentity(t.Context(), localCore(t), host, identityPlane{},
		newSetupMode(resource.SetupRequired), discard())
	require.NoError(t, err)

	_, err = local.accounts.Setup(t.Context(), httpapi.NewAccount{Username: testOwner, Password: testPassword})
	require.NoError(t, err)

	session, err := local.accounts.Login(t.Context(), testOwner, testPassword)
	require.NoError(t, err)

	store, err := dbstore.NewCredentials(host.db, host.engine)
	require.NoError(t, err)

	pairings, err := dbstore.NewPairings(host.db, host.engine)
	require.NoError(t, err)

	return switchHost{
		host: host, local: local, store: store, pairings: pairings,
		verifier: auth.NewVerifier(store, nil), session: auth.Token(session.Token), startedAt: time.Now(),
	}
}

// issuerCore is a configuration with a reachable issuer.
func issuerCore(t *testing.T) config.Core {
	t.Helper()

	provider := providerForProbe(t)

	core := config.Default()
	core.Principal = "ada"
	core.Auth = config.Auth{
		Issuer:      provider.URL,
		ClientID:    "prusa-connect",
		RedirectURI: "http://localhost:8080/api/v1/auth/callback",
	}

	return core
}

// startWithIssuer starts the identity layer with an issuer on the same database.
func (s switchHost) startWithIssuer(t *testing.T, core config.Core) identity {
	t.Helper()

	who, err := buildIdentity(t.Context(), core, s.host, identityPlane{},
		newSetupMode(resource.SetupRequired), discard())
	require.NoError(t, err)

	return who
}

func (s switchHost) mint(t *testing.T, spec auth.APISpec) auth.Token {
	t.Helper()

	spec.Name = "script"
	spec.Scopes = []string{"administer"}

	token, _, err := auth.IssueAPI(t.Context(), s.store, spec, s.startedAt)
	require.NoError(t, err)

	return token
}

func (s switchHost) works(t *testing.T, token auth.Token) bool {
	t.Helper()

	_, err := s.verifier.Verify(t.Context(), token, auth.TransportHTTP)
	if err != nil {
		require.True(t, auth.Refused(err), "a verify failed for another reason: %v", err)
	}

	return err == nil
}

func (s switchHost) paired(t *testing.T, subject string) bool {
	t.Helper()

	_, err := s.pairings.Lookup(t.Context(), "prusa-account", subject)
	if errors.Is(err, auth.ErrNoPairing) {
		return false
	}

	require.NoError(t, err)

	return true
}

func (s switchHost) pair(t *testing.T, subject, principal string) {
	t.Helper()

	s.save(t, auth.Pairing{Subject: subject, Principal: principal})
}

func (s switchHost) save(t *testing.T, pairing auth.Pairing) {
	t.Helper()

	pairing.Provider = "prusa-account"
	pairing.CreatedAt = s.startedAt

	require.NoError(t, s.pairings.Save(t.Context(), pairing))
}

// TestASwitchToAnIssuerEndsTheLocalCredentials is a server set up with local
// accounts and then started with an issuer on the same database. Nobody can
// sign in with a password any more, so nothing may act as a local account.
// What belongs to a person at the issuer or to a service account stays.
func TestASwitchToAnIssuerEndsTheLocalCredentials(t *testing.T) {
	t.Parallel()

	s := newSwitchHost(t)

	key := s.mint(t, auth.APISpec{Subject: "user:operator"})
	service := s.mint(t, auth.APISpec{Subject: "service_account:ci", MintedBy: "user:operator"})
	s.pair(t, "4711", "user:operator")
	s.pair(t, "4712", "user:ada")

	// What the local administrator wrote for others: a key for a person, a
	// pairing onto a service account, and a pairing at the end of a chain the
	// administrator is the root of.
	mintedForAda := s.mint(t, auth.APISpec{Subject: "user:ada", MintedBy: "user:operator"})
	s.save(t, auth.Pairing{Subject: "4713", Principal: "service_account:ci", CreatedBy: "user:operator"})
	s.save(t, auth.Pairing{
		Subject: "4714", Principal: "user:ada", CreatedBy: "user:ada", RootCreator: "user:operator",
	})

	// A person at the issuer, signed in before this start.
	subjects, err := dbstore.NewOIDCSubjects(s.host.db, s.host.engine)
	require.NoError(t, err)
	require.NoError(t, subjects.Record(t.Context(), auth.OIDCSubject{
		Principal: "ada", Issuer: "https://issuer.example", Subject: "ada",
		FirstSeen: s.startedAt, LastSeen: s.startedAt,
	}))

	adaSession, _, err := auth.Issue(t.Context(), s.store, "ada", auth.KindSession, s.startedAt)
	require.NoError(t, err)

	adaKey := s.mint(t, auth.APISpec{Subject: "user:ada"})

	// An app the local administrator approved, not yet collected.
	issued, err := s.local.appPairings.Request(t.Context(), httpapi.AppPairingRequest{
		AppName: "app", Scopes: []string{"administer"}, ClientAddress: "10.0.0.9",
	})
	require.NoError(t, err)

	generation, err := s.store.Generation(t.Context(), "user:operator")
	require.NoError(t, err)
	require.NoError(t, s.local.appPairings.Decide(t.Context(), httpapi.AppPairingDecision{
		UserCode: issued.UserCode, Approve: true, DecidedBy: "user:operator", Root: "user:operator",
		Scopes: []string{"administer"},
		Fence:  httpapi.CredentialFence{Subject: generation, Minter: generation, Root: generation},
	}))

	core := issuerCore(t)

	for start := range 2 {
		who := s.startWithIssuer(t, core)

		require.False(t, s.works(t, s.session), "start %d: the local session still works", start)
		require.False(t, s.works(t, key), "start %d: the local api credential still works", start)
		require.False(t, s.paired(t, "4711"), "start %d: an outside account still acts as the local one", start)
		require.False(t, s.works(t, mintedForAda), "start %d: a key the local account minted for a person works", start)
		require.False(t, s.paired(t, "4713"), "start %d: a pairing the local account wrote still works", start)
		require.False(t, s.paired(t, "4714"), "start %d: a pairing under the local account's chain works", start)

		_, err = who.appPairings.Collect(t.Context(), issued.DeviceCode)
		require.Error(t, err, "start %d: an app collected what the local administrator approved", start)

		require.True(t, s.works(t, service), "start %d: the key the local account minted for a service account ended",
			start)
		require.True(t, s.works(t, adaSession), "start %d: the session of a person at the issuer ended", start)
		require.True(t, s.works(t, adaKey), "start %d: the api credential of a person at the issuer ended", start)
		require.True(t, s.paired(t, "4712"), "start %d: the pairing onto a person at the issuer ended", start)
	}

	accounts, err := s.local.people.accounts.List(t.Context())
	require.NoError(t, err)
	require.Len(t, accounts, 1, "the local account itself is kept, so a switch back still works")
}

// TestALaterStartKeepsWhatWasWrittenUnderTheIssuer: the accounts and their
// grants stay, so an administrator at the issuer may pair an outside account
// to a local account's id or mint for it. A restart must not undo that.
func TestALaterStartKeepsWhatWasWrittenUnderTheIssuer(t *testing.T) {
	t.Parallel()

	s := newSwitchHost(t)
	core := issuerCore(t)

	who := s.startWithIssuer(t, core)

	_, err := who.pairings.Pair(t.Context(), httpapi.NewPairing{
		Provider: "prusa-account", Subject: "4711", Principal: "user:operator", CreatedBy: "user:ada",
	})
	require.NoError(t, err)

	key := s.mint(t, auth.APISpec{Subject: "user:operator", MintedBy: "user:ada"})

	s.startWithIssuer(t, core)

	require.True(t, s.paired(t, "4711"), "a pairing written while the issuer ran was deleted by a restart")
	require.True(t, s.works(t, key), "an api credential minted while the issuer ran was ended by a restart")
}

// TestASwitchEndsWhatALocalAccountHeldUnderAnIssuersID is an issuer whose
// subject for a person is the same id as a local account, and that person
// signed in at the issuer before the server ran local accounts. The session
// opened with the local password still ends on the switch, and the person
// signs in at the issuer again.
func TestASwitchEndsWhatALocalAccountHeldUnderAnIssuersID(t *testing.T) {
	t.Parallel()

	host := testHost(t)
	now := time.Now()

	subjects, err := dbstore.NewOIDCSubjects(host.db, host.engine)
	require.NoError(t, err)
	require.NoError(t, subjects.Record(t.Context(), auth.OIDCSubject{
		Principal: "operator", Issuer: "https://issuer.example", Subject: "operator", FirstSeen: now, LastSeen: now,
	}))

	local, err := buildIdentity(t.Context(), localCore(t), host, identityPlane{},
		newSetupMode(resource.SetupRequired), discard())
	require.NoError(t, err)

	_, err = local.accounts.Setup(t.Context(), httpapi.NewAccount{Username: testOwner, Password: testPassword})
	require.NoError(t, err)

	session, err := local.accounts.Login(t.Context(), testOwner, testPassword)
	require.NoError(t, err)

	s := switchHost{host: host}
	s.startWithIssuer(t, issuerCore(t))

	store, err := dbstore.NewCredentials(host.db, host.engine)
	require.NoError(t, err)

	_, err = auth.NewVerifier(store, nil).Verify(t.Context(), auth.Token(session.Token), auth.TransportHTTP)
	require.True(t, auth.Refused(err), "a session opened with the local password survived the switch")
}

// TestAnUpgradedIssuerServerEndsTheLocalCredentialsOnce is a server that
// already ran an issuer on a build that recorded no login mode, with local
// credentials left from before. Its first start on this build is the switch,
// and the start after it ends nothing written in between.
func TestAnUpgradedIssuerServerEndsTheLocalCredentialsOnce(t *testing.T) {
	t.Parallel()

	s := newSwitchHost(t)
	key := s.mint(t, auth.APISpec{Subject: "user:operator"})

	_, err := s.host.db.ExecContext(t.Context(), `DELETE FROM auth_login_mode`)
	require.NoError(t, err)

	core := issuerCore(t)
	s.startWithIssuer(t, core)

	require.False(t, s.works(t, s.session), "the local session survived the upgrade")
	require.False(t, s.works(t, key), "the local api credential survived the upgrade")

	later := s.mint(t, auth.APISpec{Subject: "user:operator", MintedBy: "user:ada"})

	s.startWithIssuer(t, core)

	require.True(t, s.works(t, later), "the start after the upgrade ended a key written under the issuer")
}

// TestAStoreThatCannotAnswerRefusesTheStart: a credential the switch could not
// end must not stay working behind a server that started. The mode is not
// written, so the next start ends the rest.
func TestAStoreThatCannotAnswerRefusesTheStart(t *testing.T) {
	t.Parallel()

	s := newSwitchHost(t)
	s.pair(t, "4711", "user:operator")

	_, err := s.host.db.ExecContext(t.Context(), `ALTER TABLE auth_pairing RENAME TO auth_pairing_aside`)
	require.NoError(t, err)

	core := issuerCore(t)

	_, err = buildIdentity(t.Context(), core, s.host, identityPlane{},
		newSetupMode(resource.SetupRequired), discard())
	require.ErrorContains(t, err, "end the credentials of the local accounts")

	modes, err := dbstore.NewLoginMode(s.host.db, s.host.engine)
	require.NoError(t, err)

	mode, err := modes.Get(t.Context())
	require.NoError(t, err)
	require.Equal(t, loginModeLocal, mode, "a failed switch was recorded as done")

	_, err = s.host.db.ExecContext(t.Context(), `ALTER TABLE auth_pairing_aside RENAME TO auth_pairing`)
	require.NoError(t, err)

	s.startWithIssuer(t, core)
	require.False(t, s.paired(t, "4711"), "the start after a failed one left the pairing in place")
}
