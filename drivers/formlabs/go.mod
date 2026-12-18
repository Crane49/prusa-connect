// The Formlabs dialect: a Form Studio 1, or another Formlabs resin printer,
// reached through Formlabs' own PreFormServer and, when an operator configures
// it, the Formlabs Dashboard Web API.
//
// It is a module of its own for the reason the Moonraker example gives: a
// dialect for somebody else's machine is admitted to a binary by a build
// configuration and by nothing else (ADR-20260901-7t4). It needs nothing past
// the standard library and the sdk.
module github.com/crane49/prusa-driver-formlabs

go 1.27.5

require github.com/prusa3d/prusa-connect/sdk v0.0.0

replace github.com/prusa3d/prusa-connect/sdk => ../../sdk
