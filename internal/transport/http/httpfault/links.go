package httpfault

import (
	"net/http"

	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// The params of the refusals of accept, join, leave and access on a link.
const (
	paramNamePlace   = "place"
	paramNameServers = "servers"
	paramNameAddress = "address"
	paramNameFolder  = "folder"
	paramNamePort    = "port"
)

// The refusals about this server: its settings or its place in the network do
// not allow the operation. Each is 409, because the request is sound.
var (
	linkDeclaredInFile = fault.Register(
		fault.DomainResource(), "LINK_DECLARED_IN_FILE", http.StatusConflict, fault.Document(
			"The link is declared in the configuration file of this server, which the API never writes",
			"file names the configuration file. Change the link there and restart the server, or remove "+
				"its block from the file, restart, and try again.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource, paramNameFile,
		))

	linkHasPlace = fault.Register(
		fault.DomainResource(), "LINK_HAS_PLACE", http.StatusConflict, fault.Document(
			"This server already has a place in a network",
			"place names it. To give the place up and join the other server, send the request again with "+
				"replace_place. The server keeps its key.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource, paramNamePlace,
		))

	linkHasServersBelow = fault.Register(
		fault.DomainResource(), "LINK_HAS_SERVERS_BELOW", http.StatusConflict, fault.Document(
			"Other servers are connected below this one, so it cannot join or leave a network",
			"servers names them. Revoke each of them here, then try again. A server that left stays in the "+
				"list until you revoke it, and a revoked server joins this one again only under another name.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource, paramNameServers,
		))

	linkDataElsewhere = fault.Register(
		fault.DomainResource(), "LINK_DATA_ELSEWHERE", http.StatusConflict, fault.Document(
			"The link keeps its key in a folder this server did not give it",
			"folder is the one this server gives the link. Switch the link off, move the files of its "+
				"data_dir there, set data_dir to that folder, switch the link on, and try again.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource, paramNameFolder,
		))

	linkEncryptionInUse = fault.Register(
		fault.DomainResource(), "LINK_ENCRYPTION_IN_USE", http.StatusConflict, fault.Document(
			"Servers below this one connect with the encryption it has, and a change would disconnect them",
			"servers names them. Leave tls out of the request to keep the encryption. To change it, revoke each "+
				"of those servers here, also one that left, then try again. They join this one again only under "+
				"other names.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource, paramNameServers,
		))

	linkNotJoined = fault.Register(
		fault.DomainResource(), "LINK_NOT_JOINED", http.StatusConflict, fault.Document(
			"This server is under no other server, so there is none to allow anything",
			"Put this server under another one with join-link, which takes parent_access too.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource,
		))

	linkOtherExists = fault.Register(
		fault.DomainResource(), "LINK_OTHER_EXISTS", http.StatusConflict, fault.Document(
			"This server declares another link, and it can be in one network only",
			"found names it. Remove that link on the Extensions page, or its block in the configuration file "+
				"and restart the server. A link that is switched off counts too. Then try again.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource, paramNameFound,
		))

	linkChanged = fault.Register(
		fault.DomainResource(), "LINK_CHANGED", http.StatusConflict, fault.Document(
			"Somebody else changed the link while this operation ran, and their change stays",
			"Read the link with get-link, check that the change still fits, and send the request again.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource,
		))

	linkRequestChanged = fault.Register(
		fault.DomainResource(), "LINK_REQUEST_CHANGED", http.StatusConflict, fault.Document(
			"No server with the fingerprint you compared waits under this name now",
			"Read the link with get-link. When a request under this name is still there, compare its public_key "+
				"with the server that asks, then approve that key.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource, paramNameName,
		))

	linkRevocationsNotKept = fault.Register(
		fault.DomainResource(), "LINK_REVOCATIONS_NOT_KEPT", http.StatusConflict, fault.Document(
			"This server revoked others below it, and the installed Fractal module would forget that",
			"Install the release of the Fractal module this server offers, then switch the link off and on, so "+
				"the module writes them down. Then send the request again.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource,
		))

	linkFolderNotWritable = fault.Register(
		fault.DomainResource(), "LINK_FOLDER_NOT_WRITABLE", http.StatusConflict, fault.Document(
			"This server cannot write the folder it keeps the certificates of the link in",
			"folder names it. It is beside the file core.overlay names. Let this server write there, or point "+
				"core.overlay at a volume it can write, restart it, and try again.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameResource, paramNameFolder,
		))
)

// The ways the address of the server above can fail. Each is 422: the request
// names an address, and this server cannot join a server there.
var (
	linkAddressUnknown = fault.Register(
		fault.DomainResource(), "LINK_ADDRESS_UNKNOWN", http.StatusUnprocessableEntity, fault.Document(
			"The name of the server above does not resolve to an address",
			"Check the spelling of the name. If it is right, use the IP address of that server, or add "+
				"the name to the DNS server this server asks.",
			fault.RetryAllowed,
			fault.ShowDetail,
			paramNameAddress,
		))

	linkPortRefused = fault.Register(
		fault.DomainResource(), "LINK_PORT_REFUSED", http.StatusUnprocessableEntity, fault.Document(
			"The server above answers, and nothing listens on the port",
			"On the server above, open the Fractal page and let other servers join it. If it runs in a "+
				"container, publish the port as that page shows, then try again.",
			fault.RetryAllowed,
			fault.ShowDetail,
			paramNameAddress,
		))

	linkNoAnswer = fault.Register(
		fault.DomainResource(), "LINK_NO_ANSWER", http.StatusUnprocessableEntity, fault.Document(
			"Nothing answered at the address of the server above",
			"Check that the server above runs and that the address is right. Then check that no firewall "+
				"between the two servers blocks the port.",
			fault.RetryAllowed,
			fault.ShowDetail,
			paramNameAddress,
		))

	linkPortUnreachable = fault.Register(
		fault.DomainResource(), "LINK_PORT_UNREACHABLE", http.StatusUnprocessableEntity, fault.Document(
			"The join port of the server above answers, and another port a join needs does not work",
			"port names it: messages or files. Open that port in every firewall between the two servers, and "+
				"publish it if the server above runs in a container. The Fractal page there lists the number of "+
				"each port. If it is not the one in address, send it as messages_port or files_port.",
			fault.RetryAllowed,
			fault.ShowDetail,
			paramNamePort, paramNameAddress,
		))

	linkCertificateMismatch = fault.Register(
		fault.DomainResource(), "LINK_CERTIFICATE_MISMATCH", http.StatusUnprocessableEntity, fault.Document(
			"The certificate of the server above is not valid for the address, or not valid now",
			"found lists the names the certificate covers. Use one of them as the address, or let the "+
				"server above accept servers again under the address you use. If the names match, compare "+
				"the clocks of both servers.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameAddress, paramNameFound,
		))

	linkNotFractal = fault.Register(
		fault.DomainResource(), "LINK_NOT_FRACTAL", http.StatusUnprocessableEntity, fault.Document(
			"Something answers at the address, and it is not the join port of a Fractal server",
			"Use the join port the Fractal page of the server above lists, which is 4222 by default. The "+
				"address of its web page has another port.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameAddress,
		))

	linkAuthorityNotPresented = fault.Register(
		fault.DomainResource(), "LINK_AUTHORITY_NOT_PRESENTED", http.StatusUnprocessableEntity, fault.Document(
			"The server above presents its certificate without the authority that signed it",
			"Copy the certificate of that authority to this server and join with tls set to files, or let "+
				"the server above accept servers with certificates this server creates by itself.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameAddress,
		))

	linkAuthorityNotTrusted = fault.Register(
		fault.DomainResource(), "LINK_AUTHORITY_NOT_TRUSTED", http.StatusUnprocessableEntity, fault.Document(
			"The server above does not present the certificate authority this server was told to trust",
			"found is the fingerprint of the authority it presents now. Compare it with the one the Fractal "+
				"page of the server above shows. Join with it only when the two are the same, because "+
				"another machine may be answering at the address.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameAddress, paramNameFound,
		))

	linkEncryptionDiffers = fault.Register(
		fault.DomainResource(), "LINK_ENCRYPTION_DIFFERS", http.StatusUnprocessableEntity, fault.Document(
			"One of the two servers encrypts the connection and the other does not",
			"Use the same tls setting on both servers. The detail says which of them encrypts.",
			fault.RetryNever,
			fault.ShowDetail,
			paramNameAddress,
		))
)

// LinkDeclaredInFile refuses to change a link the operator declared in their
// own file.
func LinkDeclaredInFile(resource, file string) *fault.Fault {
	return linkDeclaredInFile.New(resource+" is declared in the configuration file").With(
		fault.StringParam(paramNameResource, resource), fault.StringParam(paramNameFile, file))
}

// CodeLinkDeclaredInFile names a link the API may not change.
func CodeLinkDeclaredInFile() fault.Code { return linkDeclaredInFile.Code() }

// LinkHasPlace refuses a join of a server that already has a place.
func LinkHasPlace(resource, place string) *fault.Fault {
	return linkHasPlace.New("this server is at "+place).With(
		fault.StringParam(paramNameResource, resource), fault.StringParam(paramNamePlace, place))
}

// CodeLinkHasPlace names a join refused for the place this server has.
func CodeLinkHasPlace() fault.Code { return linkHasPlace.Code() }

// LinkHasServersBelow refuses to move a server other servers are below.
func LinkHasServersBelow(resource, servers string) *fault.Fault {
	return linkHasServersBelow.New("below this server: "+servers).With(
		fault.StringParam(paramNameResource, resource), fault.StringParam(paramNameServers, servers))
}

// CodeLinkHasServersBelow names a refusal for the servers below this one.
func CodeLinkHasServersBelow() fault.Code { return linkHasServersBelow.Code() }

// LinkDataElsewhere refuses to move a link whose key is in a directory of the
// operator's own, because the move would leave the key behind.
func LinkDataElsewhere(resource, folder string) *fault.Fault {
	return linkDataElsewhere.New("data_dir of "+resource+" is not "+folder).With(
		fault.StringParam(paramNameResource, resource), fault.StringParam(paramNameFolder, folder))
}

// CodeLinkDataElsewhere names a link with a data directory of its own.
func CodeLinkDataElsewhere() fault.Code { return linkDataElsewhere.Code() }

// LinkEncryptionInUse refuses to change the encryption servers below use.
func LinkEncryptionInUse(resource, servers string) *fault.Fault {
	return linkEncryptionInUse.New("below this server: "+servers).With(
		fault.StringParam(paramNameResource, resource), fault.StringParam(paramNameServers, servers))
}

// CodeLinkEncryptionInUse names a change of encryption refused for the servers
// below this one.
func CodeLinkEncryptionInUse() fault.Code { return linkEncryptionInUse.Code() }

// LinkNotJoined refuses to change what a server above may do when there is
// none.
func LinkNotJoined(resource string) *fault.Fault {
	return linkNotJoined.New(resource + " joins no server").With(fault.StringParam(paramNameResource, resource))
}

// CodeLinkNotJoined names a link with no server above it.
func CodeLinkNotJoined() fault.Code { return linkNotJoined.Code() }

// LinkOtherExists refuses to set up a link beside another one.
func LinkOtherExists(resource, other string) *fault.Fault {
	return linkOtherExists.New(other+" is declared beside "+resource).With(
		fault.StringParam(paramNameResource, resource), fault.StringParam(paramNameFound, other))
}

// CodeLinkOtherExists names a server that declares another link.
func CodeLinkOtherExists() fault.Code { return linkOtherExists.Code() }

// LinkChanged refuses to write over a change somebody else made meanwhile.
func LinkChanged(resource string) *fault.Fault {
	return linkChanged.New(resource + " was changed meanwhile").With(fault.StringParam(paramNameResource, resource))
}

// CodeLinkChanged names a link that changed while an operation ran.
func CodeLinkChanged() fault.Code { return linkChanged.Code() }

// LinkRequestChanged refuses to approve another request than the one the
// person compared.
func LinkRequestChanged(resource, node string) *fault.Fault {
	return linkRequestChanged.New("the request of "+node+" is gone or has another key").With(
		fault.StringParam(paramNameResource, resource), fault.StringParam(paramNameName, node))
}

// CodeLinkRequestChanged names a join request that is not the compared one.
func CodeLinkRequestChanged() fault.Code { return linkRequestChanged.Code() }

// LinkRevocationsNotKept refuses to clear the data of a module that keeps a
// revocation nowhere else.
func LinkRevocationsNotKept(resource string) *fault.Fault {
	return linkRevocationsNotKept.New(
		"the module of " + resource + " has a revocation that its file of revocations does not name").With(
		fault.StringParam(paramNameResource, resource))
}

// CodeLinkRevocationsNotKept names a module that would forget its revocations.
func CodeLinkRevocationsNotKept() fault.Code { return linkRevocationsNotKept.Code() }

// LinkFolderNotWritable reports the folder of the link certificates, which this
// server cannot write.
func LinkFolderNotWritable(resource, folder string) *fault.Fault {
	return linkFolderNotWritable.New("this server cannot write "+folder).With(
		fault.StringParam(paramNameResource, resource), fault.StringParam(paramNameFolder, folder))
}

// CodeLinkFolderNotWritable names a folder this server cannot write.
func CodeLinkFolderNotWritable() fault.Code { return linkFolderNotWritable.Code() }

// LinkAddressUnknown reports a name that does not resolve.
func LinkAddressUnknown(address string) *fault.Fault {
	return linkAddressUnknown.New("no address is known for " + address).With(
		fault.StringParam(paramNameAddress, address))
}

// CodeLinkAddressUnknown names a name that does not resolve.
func CodeLinkAddressUnknown() fault.Code { return linkAddressUnknown.Code() }

// LinkPortRefused reports a port nothing listens on.
func LinkPortRefused(address string) *fault.Fault {
	return linkPortRefused.New("the connection to " + address + " was refused").With(
		fault.StringParam(paramNameAddress, address))
}

// CodeLinkPortRefused names a port nothing listens on.
func CodeLinkPortRefused() fault.Code { return linkPortRefused.Code() }

// LinkNoAnswer reports an address nothing answered at in time.
func LinkNoAnswer(address string) *fault.Fault {
	return linkNoAnswer.New(address + " did not answer").With(
		fault.StringParam(paramNameAddress, address))
}

// CodeLinkNoAnswer names an address nothing answered at.
func CodeLinkNoAnswer() fault.Code { return linkNoAnswer.Code() }

// LinkPortUnreachable reports a port beside the join port that a join needs.
// problem is a clause that says how it fails.
func LinkPortUnreachable(port, address, problem string) *fault.Fault {
	return linkPortUnreachable.New("the port "+port+" at "+address+" does not work: "+problem).With(
		fault.StringParam(paramNamePort, port), fault.StringParam(paramNameAddress, address))
}

// CodeLinkPortUnreachable names a port beside the join port that fails.
func CodeLinkPortUnreachable() fault.Code { return linkPortUnreachable.Code() }

// LinkCertificateMismatch reports a certificate that does not cover the
// address, or whose time is over. names is what the certificate covers.
func LinkCertificateMismatch(address, names string, cause error) *fault.Fault {
	return linkCertificateMismatch.New("the certificate does not fit "+address).With(
		fault.StringParam(paramNameAddress, address), fault.StringParam(paramNameFound, names)).Wrap(cause)
}

// CodeLinkCertificateMismatch names a certificate that does not cover the
// address.
func CodeLinkCertificateMismatch() fault.Code { return linkCertificateMismatch.Code() }

// LinkNotFractal reports an address where something else answers.
func LinkNotFractal(address string) *fault.Fault {
	return linkNotFractal.New(address + " is not the join port of a Fractal server").With(
		fault.StringParam(paramNameAddress, address))
}

// CodeLinkNotFractal names an address where something else answers.
func CodeLinkNotFractal() fault.Code { return linkNotFractal.Code() }

// LinkAuthorityNotPresented reports a chain that holds no authority.
func LinkAuthorityNotPresented(address string) *fault.Fault {
	return linkAuthorityNotPresented.New(address + " presents no certificate authority").With(
		fault.StringParam(paramNameAddress, address))
}

// CodeLinkAuthorityNotPresented names a chain that holds no authority.
func CodeLinkAuthorityNotPresented() fault.Code { return linkAuthorityNotPresented.Code() }

// LinkAuthorityNotTrusted reports an authority that is not the one the request
// names. found is the fingerprint of the one presented.
func LinkAuthorityNotTrusted(address, found string) *fault.Fault {
	return linkAuthorityNotTrusted.New(address+" presents another certificate authority").With(
		fault.StringParam(paramNameAddress, address), fault.StringParam(paramNameFound, found))
}

// CodeLinkAuthorityNotTrusted names an authority the request does not name.
func CodeLinkAuthorityNotTrusted() fault.Code { return linkAuthorityNotTrusted.Code() }

// LinkEncryptionDiffers reports two servers that disagree about TLS. encrypts
// says whether the server above is the one that encrypts.
func LinkEncryptionDiffers(address string, encrypts bool) *fault.Fault {
	detail := address + " does not encrypt the connection and this request does"
	if encrypts {
		detail = address + " encrypts the connection and this request does not"
	}

	return linkEncryptionDiffers.New(detail).With(fault.StringParam(paramNameAddress, address))
}

// CodeLinkEncryptionDiffers names two servers that disagree about TLS.
func CodeLinkEncryptionDiffers() fault.Code { return linkEncryptionDiffers.Code() }
