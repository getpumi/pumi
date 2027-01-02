// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"context"
	"errors"
	"io"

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
// fails here when ctx is already done, because the streaming way starts the
// handler before it looks at ctx, and a call past its deadline is not started.
//
// connectinprocess runs the handler of a unary call on the caller's goroutine
// and never looks at ctx, and runs the handler of a streaming call on its own
// goroutine, where the caller stops waiting once ctx is done. So a unary call
// with a deadline is made as a streaming one. A unary call without a deadline
// keeps the direct way, on which a cancel of ctx does not stop it either, and a
// streaming call needs no change. Response headers and trailers may be missing
// after a unary call that is made as a streaming one; Form 31 uses none.
func (t inProcess) NewClientStream(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
	if _, ok := ctx.Deadline(); !ok {
		return t.calls.NewClientStream(ctx, spec)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if spec.StreamType != connect.StreamTypeUnary {
		return t.calls.NewClientStream(ctx, spec)
	}
	spec.StreamType = connect.StreamTypeBidi
	stream, err := t.calls.NewClientStream(ctx, spec)
	if err != nil {
		return nil, err
	}
	return unaryAsStream{stream}, nil
}

// unaryAsStream is the client's side of a unary call that is made as a
// streaming one.
type unaryAsStream struct {
	connect.ClientStream
}

// Send sends the request. A streaming call's Send returns io.EOF when the
// handler ended before it read the request, and only Receive gives the
// handler's error. connect's CallUnary returns an error of Send without a call
// of Receive, so Send returns nil then, and Receive gives the error.
func (s unaryAsStream) Send(msg any) error {
	if err := s.ClientStream.Send(msg); !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}
