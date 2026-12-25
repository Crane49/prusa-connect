package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

const (
	acceptLinkURL = linkPath + "/accept"
	joinLinkURL   = linkPath + "/join"
	leaveLinkURL  = linkPath + "/leave"
	accessLinkURL = linkPath + "/access"
)

// The steps a link is at on its way under another server.
const (
	LinkStepNotConfigured = "not_configured"
	LinkStepJoining       = "joining"
	LinkStepWaiting       = "waiting_for_approval"
	LinkStepConnected     = "connected"
	LinkStepUnreachable   = "unreachable"
	LinkStepRefused       = "refused"
)

// What the server above refused.
const (
	LinkRefusalWaiting     = "waiting"
	LinkRefusalRemoved     = "removed"
	LinkRefusalCredential  = "credential"
	LinkRefusalCollision   = "collision"
	LinkRefusalUnavailable = "unavailable"
	LinkRefusalOther       = "other"
)

// How a link encrypts its connections.
const (
	LinkTLSAuto  = "auto"
	LinkTLSFiles = "files"
	LinkTLSOff   = "off"
)

// What the server above may do with the printers of this one.
const (
	LinkParentView     = "view"
	LinkParentAll      = "all"
	LinkParentSelected = "selected"
)

// LinkProcedure is where a link stands between accept, join, leave and access.
type LinkProcedure struct {
	Step   string `json:"step"             doc:"Where this server is on its way under the server above. not_configured is a server that names none, so a server at the top of the network reads it too." example:"waiting_for_approval"                                enum:"not_configured,joining,waiting_for_approval,connected,unreachable,refused"`
	Reason string `json:"reason,omitempty" doc:"Why the link is at this step, for a person to read. Absent when there is nothing to add."                                                                example:"the server waits for an administrator to approve it"`

	Refusal string `json:"refusal,omitempty" doc:"What the server above answered while uplink.state is denied: waiting for an administrator to approve this server, removed when it revoked this one, collision when another server has the name, credential when it did not accept join.credential, unavailable when it can take no server now, and other. Absent while nothing is refused." example:"waiting" enum:"waiting,removed,credential,collision,unavailable,other"`

	MayConfigure bool `json:"may_configure" doc:"Whether the caller has the rights accept-link, join-link, leave-link and set-link-access need. An operation can still refuse a request for another reason, such as a link declared in the configuration file." example:"true"`

	Address   string     `json:"address,omitempty" doc:"What to enter as the address on a server that joins this one. Absent while this server accepts none."                                   example:"hq.example.com"`
	Ports     []LinkPort `json:"ports,omitempty"   doc:"The ports a server below has to reach on this one. Absent while this server accepts none. This server does not test them from outside."`
	Container bool       `json:"container"         doc:"Whether this server runs in a container, so the ports have to be published on the machine it runs on."`

	TLS string `json:"tls,omitempty" doc:"How the link encrypts its connections: auto with a certificate of this server's own authority, files with certificate files a person named, off not at all. accept and join keep it when the request leaves tls out. The answer never names the files. Absent while this server neither accepts nor joins." example:"auto" enum:"auto,files,off"`

	AuthorityFingerprint string `json:"authority_fingerprint,omitempty" doc:"The SHA-256 fingerprint of the certificate authority this server signs its link certificate with. A person compares it with what a joining server shows. Absent before the first accept or join." example:"3A:5F:0C:91:7E:22:B4:68:D0:19:AC:43:57:8B:E6:F1:02:9D:C8:75:3E:B1:60:4A:97:FD:28:06:5B:CE:84:1F"`
	ParentFingerprint    string `json:"parent_fingerprint,omitempty"    doc:"The same fingerprint as the server above presents it. Only a dry run of join answers it, and join takes it back as fingerprint."                                                                  example:"B7:1D:44:E9:80:36:5A:CF:12:6B:F8:93:0E:A5:7C:21:D6:4F:88:3B:C0:59:E2:17:6A:9D:34:FB:05:78:AE:62"`

	ParentAccess string `json:"parent_access,omitempty" doc:"What this server allows the server above to do with its printers. Absent when no join-link or set-link-access decided it for the server above." example:"view" enum:"view,all,selected"`

	Install *LinkInstall `json:"install,omitempty" doc:"The module the real call would install, with everything it asks for. The real call grants all of it. Only a dry run of accept or join answers it, and only when the module is missing or was installed without an approval."`

	Resets []string `json:"resets,omitempty" doc:"The settings of the link the real call would remove, by name, because they would undo what it decides. command_principal is the only one: with another value than node, a command from the server above has the rights of the module, and parent_access does not limit it. Only a dry run of join or set-link-access answers it."`

	Devices []string `json:"devices,omitempty" doc:"The printers the server above may control while parent_access is selected, by id, for a client to change the list and send it back. It leaves out a printer the caller does not administer and one this server no longer has. Absent when none is left." maxItems:"1000"`
}

// LinkInstall is the module accept or join would install.
type LinkInstall struct {
	Module   string         `json:"module"   doc:"The module path of the release this server offers."                                                                                                                                     example:"github.com/prusa3d/fractal-link"`
	Version  string         `json:"version"  doc:"The version of that release."                                                                                                                                                           example:"1.0.0"`
	Requests ModuleRequests `json:"requests" doc:"What the release asks for, as the plan of an install answers it. listen holds the ports the module asks this server for. The ports a server below has to reach are in procedure.ports."`
}

// LinkPort is one port a server below has to reach.
type LinkPort struct {
	Name     string `json:"name"     doc:"What the port is, for a page to key its own words by." example:"join"                             enum:"join,messages,files"`
	Protocol string `json:"protocol" doc:"The transport protocol."                               example:"tcp"`
	Port     int    `json:"port"     doc:"The port number."                                      example:"4222"`
	Purpose  string `json:"purpose"  doc:"What a server below needs the port for."               example:"a server below asks to join here"`
}

// LinkTLSFilePaths are certificate files the operator keeps on this server.
type LinkTLSFilePaths struct {
	Certificate string `json:"certificate" minLength:"1" maxLength:"4096" doc:"The absolute path of the certificate this server presents, in PEM. It also has to cover the address the link listens on, because the link connects to itself there: 0.0.0.0 on a server that accepts others, and 127.0.0.1 on one that does not." example:"/etc/prusa/link.crt"`
	Key         string `json:"key"         minLength:"1" maxLength:"4096" doc:"The absolute path of its private key, in PEM."                                                                                                                                                                                                    example:"/etc/prusa/link.key"`
	Authority   string `json:"authority"   minLength:"1" maxLength:"4096" doc:"The absolute path of the certificate authority that signed the certificates of both servers, in PEM."                                                                                                                                             example:"/etc/prusa/ca.crt"`
}

// LinkEncryption is how a request asks for its connections to be encrypted.
type LinkEncryption struct {
	TLS             string            `json:"tls,omitempty"              enum:"auto,files,off" doc:"auto signs a certificate with this server's own authority. files takes the ones in tls_files. off encrypts nothing. When left out, the link keeps the encryption it has, and a link that neither accepts nor joins gets auto." example:"auto"`
	TLSFiles        *LinkTLSFilePaths `json:"tls_files,omitempty"                              doc:"The certificate files, required when tls is files and refused otherwise."`
	AcceptCleartext bool              `json:"accept_cleartext,omitempty"                       doc:"Has to be true when tls is off: anybody on the network between the servers can then read and change everything they send."`
}

// LinkAccept is what a server needs to take other servers under it.
type LinkAccept struct {
	LinkEncryption

	Address  string `json:"address"             minLength:"1" maxLength:"253" doc:"The host name or the IP address the servers below reach this server at, with no port."                                                        example:"hq.example.com"`
	AskFirst *bool  `json:"ask_first,omitempty"                               doc:"Whether a person approves each new server. When left out, a server that already accepts others keeps what it has, and another one gets true." example:"true"`
}

// LinkJoin is what a server needs to go under another one.
type LinkJoin struct {
	LinkEncryption

	Address string `json:"address" minLength:"1" maxLength:"260" doc:"The host name or the IP address of the server above, with a port when it is not 4222."                                                        example:"hq.example.com"`
	Name    string `json:"name"    minLength:"1" maxLength:"64"  doc:"The name of this server in the network, unique under the server above. Letters, digits, underscores and hyphens, not starting with a hyphen." example:"workshop"       pattern:"^[A-Za-z0-9_][A-Za-z0-9_-]*$"`

	MessagesPort int `json:"messages_port,omitempty" minimum:"1" maximum:"65535" doc:"The port messages of the server above, for the check of a dry run. 7422 when left out. The server above names the port itself once this one has joined, so the real call does not use it." example:"7422"`
	FilesPort    int `json:"files_port,omitempty"    minimum:"1" maximum:"65535" doc:"The port files of the server above, for the check of a dry run. 8443 when left out. The real call does not use it either."                                                                 example:"8443"`

	ParentAccess string   `json:"parent_access,omitempty" enum:"view,all,selected" doc:"What the server above may do with the printers of this one: view only shows them, all controls every one including those added later, and selected controls the ones in devices. When left out, a join of the same address again keeps what was decided for it, and any other join gets view." example:"view"`
	Devices      []string `json:"devices,omitempty"                                doc:"The printers the server above may control, by id. Required when parent_access is selected and refused otherwise."                                                                                                                                                                                                                                                                                        maxItems:"1000"`
	ReplacePlace bool     `json:"replace_place,omitempty"                          doc:"Gives up the place this server has in a network and takes the new one. Without it such a server is refused."`
	Fingerprint  string   `json:"fingerprint,omitempty"                            doc:"The fingerprint a dry run answered as parent_fingerprint, after a person compared it with the one the server above shows. Required when tls is auto, and this server trusts no other authority."                                                                                               example:"B7:1D:44:E9:80:36:5A:CF:12:6B:F8:93:0E:A5:7C:21:D6:4F:88:3B:C0:59:E2:17:6A:9D:34:FB:05:78:AE:62"                 maxLength:"128"`
}

// LinkAccess is what the server above may do from now on.
type LinkAccess struct {
	ParentAccess string   `json:"parent_access"     doc:"What the server above may do with the printers of this one: view only shows them, all controls every one including those added later, and selected controls the ones in devices." enum:"view,all,selected" example:"selected"`
	Devices      []string `json:"devices,omitempty" doc:"The printers the server above may control, by id. Required when parent_access is selected and refused otherwise."                                                                                                             maxItems:"1000"`
}

type acceptLinkInput struct {
	LinkRef

	DryRun bool `doc:"Make every check and answer the link with what would change, without writing anything." query:"dry_run" example:"true"`
	Body   LinkAccept
}

type joinLinkInput struct {
	LinkRef

	DryRun bool `doc:"Make every check, connect to the server above and answer the fingerprint of its authority, without writing anything." query:"dry_run" example:"true"`
	Body   LinkJoin
}

type leaveLinkInput struct {
	LinkRef

	DryRun bool `doc:"Make every check without writing anything." query:"dry_run" example:"true"`
}

type accessLinkInput struct {
	LinkRef

	DryRun bool `doc:"Make every check and answer the link with what would change, without writing anything." query:"dry_run" example:"true"`
	Body   LinkAccess
}

type linkProcedureOutput struct {
	Body LinkInstance
}

// linkProcedureErrors is what the four operations may be refused with.
var linkProcedureErrors = []int{
	http.StatusUnauthorized,
	http.StatusForbidden,
	http.StatusNotFound,
	http.StatusConflict,
	http.StatusUnprocessableEntity,
}

// linkProcedureRights says who may call the four operations.
const linkProcedureRights = "It takes the admin role on the organization and configure_resource on the kind link, " +
	"as an install of a module does."

func registerAcceptLink(api huma.API, store LinkStore) {
	register(api, huma.Operation{
		OperationID: "accept-link",
		Method:      http.MethodPost,
		Path:        acceptLinkURL,
		Summary:     "Let other servers join under this one",
		Description: "Installs the Fractal module when this server has none, makes a certificate for the address, " +
			"writes the settings and starts the module. The answer is the link, and its procedure member lists the " +
			"ports a server below has to reach. A dry run that would install the module lists what it asks for in " +
			"procedure.install. The name is fractal, whether or not the module is installed. " +
			"Calling it again with another address or another ask_first changes only that: what the request leaves " +
			"out stays as it is. A change of the encryption is refused while servers are below this one." +
			paragraphBreak +
			linkProcedureRights,
		Tags:   []string{"resources"},
		Errors: linkProcedureErrors,
		// The module is installed inside this request, as install-module does it.
		Metadata: streams(),
	}, func(ctx context.Context, in *acceptLinkInput) (*linkProcedureOutput, error) {
		if store == nil {
			return nil, unknownLink(in.Name)
		}

		link, err := store.AcceptLinks(ctx, principalFrom(ctx), in.Name, in.Body, in.DryRun)
		if err != nil {
			return nil, err
		}

		return &linkProcedureOutput{Body: link}, nil
	})
}

func registerJoinLink(api huma.API, store LinkStore) {
	register(api, huma.Operation{
		OperationID: "join-link",
		Method:      http.MethodPost,
		Path:        joinLinkURL,
		Summary:     "Put this server under another one",
		Description: "Installs the Fractal module when this server has none, writes the settings and joins the " +
			"server at the address. Call it with dry_run first: it connects to the address, answers one error for " +
			"each way that fails, and answers the fingerprint of the certificate authority there as " +
			"procedure.parent_fingerprint. A person compares it with the one the server above shows, and the real " +
			"call takes it back." + paragraphBreak +
			"A dry run also checks the ports messages and files of the server above, and LINK_PORT_UNREACHABLE " +
			"names the one that fails. The real call checks only the address. A dry run that would " +
			"install the module lists what it asks for in procedure.install." + paragraphBreak +
			"The call answers before the server above has decided. Read get-link until procedure.step is connected. " +
			"A server that already has a place in a network is refused unless replace_place is true, and a server " +
			"with servers below it is always refused. The call removes a command_principal other than node from the " +
			"settings, because parent_access would not limit the server above otherwise." + paragraphBreak +
			linkProcedureRights,
		Tags:   []string{"resources"},
		Errors: linkProcedureErrors,
		// The module is installed inside this request, as install-module does it.
		Metadata: streams(),
	}, func(ctx context.Context, in *joinLinkInput) (*linkProcedureOutput, error) {
		if store == nil {
			return nil, unknownLink(in.Name)
		}

		link, err := store.JoinLink(ctx, principalFrom(ctx), in.Name, in.Body, in.DryRun)
		if err != nil {
			return nil, err
		}

		return &linkProcedureOutput{Body: link}, nil
	})
}

func registerLeaveLink(api huma.API, store LinkStore) {
	register(api, huma.Operation{
		OperationID: "leave-link",
		Method:      http.MethodPost,
		Path:        leaveLinkURL,
		Summary:     "Take this server out of the network it is in",
		Description: "Removes the server above from the settings, gives up the place of this server and starts the " +
			"module again. Every printer of this server leaves the control of the server above. The server keeps its key, so it can join the same server again under the same name. " +
			"The server above is told nothing: an administrator there removes this server with revoke-link-node. " +
			"A server with servers below it is refused. Leaving when there is no server above changes nothing " +
			"and answers the same body, so a retried request is safe." + paragraphBreak +
			linkProcedureRights,
		Tags:   []string{"resources"},
		Errors: linkProcedureErrors,
		// The module stops and starts again inside this request.
		Metadata: streams(),
	}, func(ctx context.Context, in *leaveLinkInput) (*linkProcedureOutput, error) {
		if store == nil {
			return nil, unknownLink(in.Name)
		}

		link, err := store.LeaveLink(ctx, principalFrom(ctx), in.Name, in.DryRun)
		if err != nil {
			return nil, err
		}

		return &linkProcedureOutput{Body: link}, nil
	})
}

func registerAccessLink(api huma.API, store LinkStore) {
	register(api, huma.Operation{
		OperationID: "set-link-access",
		Method:      http.MethodPost,
		Path:        accessLinkURL,
		Summary:     "Change what the server above may do",
		Description: "Replaces what join-link decided about the printers of this server. The control of every " +
			"printer the choice does not cover is taken back at once, also where somebody switched it on with " +
			"set-node-control. The control of a printer it covers is given at once when the server above is " +
			"connected, and otherwise when it connects. The module does not start again, unless its settings " +
			"hold a command_principal other than node. The call removes that one, because parent_access would not " +
			"limit the server above otherwise. A server with no server above it is refused." + paragraphBreak +
			"A printer that devices names is switched on again when somebody had switched it off. all switches on " +
			"no printer that somebody switched off while the choice before it covered that printer. Sending the " +
			"same all again therefore switches nothing on." + paragraphBreak +
			linkProcedureRights,
		Tags:   []string{"resources"},
		Errors: linkProcedureErrors,
	}, func(ctx context.Context, in *accessLinkInput) (*linkProcedureOutput, error) {
		if store == nil {
			return nil, unknownLink(in.Name)
		}

		link, err := store.SetLinkAccess(ctx, principalFrom(ctx), in.Name, in.Body, in.DryRun)
		if err != nil {
			return nil, err
		}

		return &linkProcedureOutput{Body: link}, nil
	})
}
