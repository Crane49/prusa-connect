package httpfault

import (
	"net/http"

	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// A printer the server runs on is refused a retirement, because its driver
// connects again at once and the machine comes back under a new id.
var deviceResident = fault.Register(
	fault.DomainPrinter(), "DEVICE_RESIDENT", http.StatusConflict, fault.Document(
		"The printer runs this server, so it cannot be removed from it",
		"Keep the printer. Its record says resident: true. To stop using this server, switch it off on the printer.",
		fault.RetryNever,
		fault.ShowDetail,
	))

// DeviceResident reports a retirement of a printer the server runs on.
func DeviceResident() *fault.Fault {
	return deviceResident.New("the printer runs this server and cannot be retired")
}

// CodeDeviceResident names the code for a retirement of a resident printer.
func CodeDeviceResident() fault.Code { return deviceResident.Code() }

// A printer another server holds is refused a retirement here while it
// reports, because it belongs to that server and is removed there
// (ADR-20261219-5m2 rule 16).
var deviceSourced = fault.Register(
	fault.DomainPrinter(), "DEVICE_SOURCED", http.StatusConflict, fault.Document(
		"The printer belongs to another server and is reporting, so it cannot be removed from this one",
		"Remove the printer on the server that holds it. Its record names that server under source.path, "+
			"and this server retires it when that server says it is gone. "+
			"Once the printer stops reporting, it can be removed here too.",
		fault.RetryNever,
		fault.ShowDetail,
	))

// DeviceSourced reports a retirement of a printer another server holds.
func DeviceSourced() *fault.Fault {
	return deviceSourced.New("the printer belongs to another server and is removed there while it reports")
}

// CodeDeviceSourced names the code for a retirement of a printer another
// server holds.
func CodeDeviceSourced() fault.Code { return deviceSourced.Code() }

// A read of a printer folder that ran out of time: the driver's command
// deadline ran out or the read outlived its bound. Nothing about the folder is
// known, and asking again is safe because a listing changes nothing. The app
// answers a read that ran out of time with it.
var listingUnfinished = fault.Register(
	fault.DomainPrinter(), "LISTING_UNFINISHED", http.StatusConflict, fault.Document(
		"The printer did not finish reading the folder",
		"Ask for the folder again once the printer is connected. An MK4S takes 12 to 15 s to list a "+
			"USB root of about 300 files, and a read still running after ten minutes is stopped.",
		fault.RetryAllowed,
		fault.ShowDetail,
		"path",
	))

// ListingUnfinished reports a read of folder that the printer did not finish.
func ListingUnfinished(folder string) *fault.Fault {
	return listingUnfinished.New("the printer did not finish reading the folder").
		With(fault.StringParam("path", folder))
}

// CodeListingUnfinished names the code for a read the printer did not finish.
func CodeListingUnfinished() fault.Code { return listingUnfinished.Code() }
