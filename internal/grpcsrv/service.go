// Package grpcsrv serves the line protocol over gRPC.
package grpcsrv

import (
	"context"
	"strconv"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"netstack/internal/lineproto"
)

// Hand-written service description: protoc is not part of this build.
var desc = grpc.ServiceDesc{
	ServiceName: "netstack.Lines",
	HandlerType: (*any)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Reply", Handler: reply}},
	Streams:     []grpc.StreamDesc{{StreamName: "Count", Handler: count, ServerStreams: true}},
}

const tick = 10 * time.Millisecond

// Register adds the Lines service and the standard health service to s.
func Register(s *grpc.Server) {
	s.RegisterService(&desc, nil)
	grpc_health_v1.RegisterHealthServer(s, health.NewServer()) // reports SERVING for the whole server
}

// New returns a server that refuses messages over 4 KiB, like the other servers' line limit.
func New() *grpc.Server {
	s := grpc.NewServer(grpc.MaxRecvMsgSize(4096))
	Register(s)
	return s
}

func reply(_ any, _ context.Context, decode func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
	in := new(wrapperspb.StringValue)
	if err := decode(in); err != nil {
		return nil, err
	}
	out, _ := lineproto.Reply(in.Value)
	return wrapperspb.String(out), nil
}

// count streams "1".."n", one per tick, and stops as soon as the client goes away.
func count(_ any, stream grpc.ServerStream) error {
	n := new(wrapperspb.Int32Value)
	if err := stream.RecvMsg(n); err != nil {
		return err
	}
	for i := int32(1); i <= n.Value; i++ {
		if err := stream.SendMsg(wrapperspb.String(strconv.Itoa(int(i)))); err != nil {
			return err
		}
		select {
		case <-stream.Context().Done():
			return stream.Context().Err()
		case <-time.After(tick):
		}
	}
	return nil
}
