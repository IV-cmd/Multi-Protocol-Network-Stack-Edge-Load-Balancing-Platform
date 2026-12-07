package grpcsrv

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func dial(t *testing.T, s *grpc.Server) *grpc.ClientConn {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(ln)
	t.Cleanup(s.Stop)
	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestReply(t *testing.T) {
	conn := dial(t, New())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	out := new(wrapperspb.StringValue)
	if err := conn.Invoke(ctx, "/netstack.Lines/Reply", wrapperspb.String("PING"), out); err != nil {
		t.Fatal(err)
	}
	if out.Value != "PONG\n" {
		t.Errorf("got %q", out.Value)
	}
}

func TestCountStopsWhenClientGivesUp(t *testing.T) {
	conn := dial(t, New())
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/netstack.Lines/Count")
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.SendMsg(wrapperspb.Int32(1000)); err != nil || stream.CloseSend() != nil {
		t.Fatal("send failed")
	}
	got := 0
	for err = stream.RecvMsg(new(wrapperspb.StringValue)); err == nil; err = stream.RecvMsg(new(wrapperspb.StringValue)) {
		got++
	}
	if got == 0 || got >= 1000 {
		t.Errorf("received %d messages, want some but not all", got)
	}
	if status.Code(err) != codes.DeadlineExceeded {
		t.Errorf("stream ended with %v", err)
	}
}

func TestHealthAndSizeLimit(t *testing.T) {
	conn := dial(t, New())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	h, err := grpc_health_v1.NewHealthClient(conn).Check(ctx, &grpc_health_v1.HealthCheckRequest{})
	if err != nil || h.Status != grpc_health_v1.HealthCheckResponse_SERVING {
		t.Errorf("health: %v, %v", h, err)
	}
	err = conn.Invoke(ctx, "/netstack.Lines/Reply", wrapperspb.String(strings.Repeat("a", 5000)), new(wrapperspb.StringValue))
	if status.Code(err) != codes.ResourceExhausted {
		t.Errorf("oversize message: got %v", err)
	}
}
