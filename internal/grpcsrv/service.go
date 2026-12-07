// Package grpcsrv serves the line protocol over gRPC.
package grpcsrv

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"netstack/internal/lineproto"
)

// Hand-written service description: protoc is not part of this build.
var desc = grpc.ServiceDesc{
	ServiceName: "netstack.Lines",
	HandlerType: (*any)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Reply", Handler: reply}},
}

// Register adds the Lines service to s.
func Register(s *grpc.Server) { s.RegisterService(&desc, nil) }

func reply(_ any, _ context.Context, decode func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
	in := new(wrapperspb.StringValue)
	if err := decode(in); err != nil {
		return nil, err
	}
	out, _ := lineproto.Reply(in.Value)
	return wrapperspb.String(out), nil
}
