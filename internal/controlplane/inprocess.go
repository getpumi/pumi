// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package controlplane

import (
	"context"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"
)

// InProcess returns the transport of embedded mode, which calls server in this
// process (decision 0161). A call whose context has a deadline fails at the
// deadline, as it does over HTTP, also when server has not answered; server's
// handler then goes on with a context that is done (decision 0744).
func InProcess(server *connect.Server) connect.Transport {
	return inProcess{calls: connectinprocess.New(server)}
}

// inProcess is the transport that InProcess returns. calls makes the calls.
type inProcess struct {
	calls connect.Transport
}

// NewClientStream opens the stream of a call of spec. A call with a deadline
// fails here when ctx is already done.
//
// connectinprocess runs the handler of a unary call on the caller's goroutine
// and never looks at ctx, and runs the handler of a streaming call on its own
// goroutine, where the caller stops waiting once ctx is done. So a unary call
// with a deadline is made as a streaming one. A call without a deadline keeps
// the direct way, on which a cancel of ctx does not stop a call either.
func (t inProcess) NewClientStream(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
	if _, ok := ctx.Deadline(); ok {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		spec.StreamType = connect.StreamTypeBidi
	}
	return t.calls.NewClientStream(ctx, spec)
}
