package httpapi

import "time"

// linkExamples are the worked examples for the links this site holds. They are
// in this file because examples.go is at the length limit this project holds
// a source file to.
//
// One story runs through them. This site joined the site above it on the
// workshop network, accepts other sites under it, and one site has joined and
// answers in under a millisecond.
func linkExamples() map[string]operationExample {
	return map[string]operationExample{
		"list-links": {Response: map[string]any{"items": []LinkInstance{exampleLink()}}},

		"get-link": {Response: exampleLink()},

		"approve-link-node": {
			Request:  approveLinkNodeBody{PublicKey: exampleLink().Nodes[0].PublicKey},
			Response: exampleLink(),
		},

		"reject-link-node": {Response: exampleLink()},

		"revoke-link-node": {Response: exampleLink()},

		"accept-link": {
			Request:  LinkAccept{Address: "workshop.example", AskFirst: new(true)},
			Response: exampleLink(),
		},

		"join-link": {
			Request: LinkJoin{
				Address:      "parent.workshop.example",
				Name:         exampleNodeID,
				ParentAccess: LinkParentAll,
				Fingerprint:  exampleParentFingerprint,
			},
			Response: exampleJoiningLink(),
		},

		"set-link-access": {
			Request:  LinkAccess{ParentAccess: LinkParentAll},
			Response: exampleLink(),
		},

		"leave-link": {Response: exampleLinkAlone()},
	}
}

// The fingerprints of the two certificate authorities in the examples.
const (
	exampleFingerprint       = "3A:5F:0C:91:7E:22:B4:68:D0:19:AC:43:57:8B:E6:F1:02:9D:C8:75:3E:B1:60:4A:97:FD:28:06:5B:CE:84:1F"
	exampleParentFingerprint = "B7:1D:44:E9:80:36:5A:CF:12:6B:F8:93:0E:A5:7C:21:D6:4F:88:3B:C0:59:E2:17:6A:9D:34:FB:05:78:AE:62"
)

// exampleJoiningLink is the link right after a join: the server above waits
// for its administrator.
func exampleJoiningLink() LinkInstance {
	link := exampleLinkAlone()
	link.Address = "tls://parent.workshop.example:4222"
	link.Uplink = &LinkUplink{
		Address: link.Address, State: "denied", Code: 8241, FaultCode: "com.prusa.fractal/JOIN_DENIED",
		Reason: "this server waits for an operator to approve it",
	}
	link.Procedure.Step, link.Procedure.Reason = LinkStepWaiting, link.Uplink.Reason
	link.Procedure.ParentAccess, link.Procedure.TLS = LinkParentAll, LinkTLSAuto

	return link
}

// exampleLinkAlone is the link of a server with no server above it or below.
func exampleLinkAlone() LinkInstance {
	link := exampleLink()
	link.Mode, link.Enrolment, link.Accepting = "child", "", false
	link.NodePath, link.Address, link.Uplink = "", "", nil
	link.Listeners, link.Nodes = []LinkListener{}, []LinkNode{}
	link.Procedure = &LinkProcedure{
		Step: LinkStepNotConfigured, MayConfigure: true, AuthorityFingerprint: exampleFingerprint,
	}

	return link
}

// exampleLink is one running link with the site above it connected and one site
// under it admitted.
func exampleLink() LinkInstance {
	beat := time.Date(2026, time.September, 11, 9, 41, 12, 0, time.UTC)
	latency := 0.84

	return LinkInstance{
		Name:    exampleLinkName,
		Kind:    "link",
		Type:    "com.github.aux.prusa3d.fractal/fractal",
		Enabled: true,
		Running: true,

		ModuleVersion: "1.0.0",

		Mode:      "parent",
		Enrolment: "inherit",
		Accepting: true,
		NodeID:    exampleNodeID,
		NodePath:  "root.workshop." + exampleNodeID,
		PublicKey: "6c5fd7a0a0a71b1f4c4b5a2ea1d5c84d0d38c6f1b9a9a2b64c8b1f2a3d4e5f60",
		Address:   "0.0.0.0",
		Uplink: &LinkUplink{
			Address:     "nats://parent.workshop.example:4222",
			State:       "connected",
			ConnectedAt: &beat,
		},
		Listeners: []LinkListener{
			{Protocol: "nats", Address: "0.0.0.0", Port: 4222},
		},
		Nodes: []LinkNode{
			{
				ID:            "26c70f1f054e7fdb",
				Role:          "child",
				Path:          "root.workshop." + exampleNodeID + ".26c70f1f054e7fdb",
				Admission:     "admitted",
				PublicKey:     "1f2e3d4c5b6a79880f1e2d3c4b5a69780e1d2c3b4a596877f0e1d2c3b4a59687",
				Address:       "172.22.0.3:35394",
				Alive:         true,
				LastHeartbeat: &beat,
				LatencyMS:     &latency,
			},
		},
		Procedure: &LinkProcedure{
			Step:         LinkStepConnected,
			MayConfigure: true,
			Address:      "workshop.example",
			Ports: []LinkPort{
				{Name: "join", Protocol: "tcp", Port: 4222, Purpose: "a server below asks to join here"},
				{
					Name:     "messages",
					Protocol: "tcp",
					Port:     7422,
					Purpose:  "a server below keeps its connection open here",
				},
				{
					Name:     "files",
					Protocol: "tcp",
					Port:     8443,
					Purpose:  "a server below fetches the files of a print here",
				},
			},
			Container:            true,
			TLS:                  LinkTLSAuto,
			AuthorityFingerprint: exampleFingerprint,
			ParentAccess:         LinkParentAll,
		},
	}
}
