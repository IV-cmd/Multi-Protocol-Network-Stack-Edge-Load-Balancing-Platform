package udpsrv

import (
	"net"
	"testing"
	"time"
)

// start serves on a free port until the test ends, and returns a client connected to it.
func start(t *testing.T, maxSize int) net.Conn {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Serve(pc, maxSize) }()
	t.Cleanup(func() {
		pc.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	c, err := net.Dial("udp", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(3 * time.Second))
	return c
}

func ask(t *testing.T, c net.Conn, msg string) string {
	c.Write([]byte(msg))
	buf := make([]byte, 64)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatalf("no reply to %q: %v", msg, err)
	}
	return string(buf[:n])
}

func TestAnswersCommands(t *testing.T) {
	c := start(t, 32)
	for msg, want := range map[string]string{"PING": "PONG\n", "ECHO hi\r\n": "hi\n", "": "ERR unknown command\n"} {
		if got := ask(t, c, msg); got != want {
			t.Errorf("%q: got %q, want %q", msg, got, want)
		}
	}
}

func TestOversizeDatagramIsDropped(t *testing.T) {
	c := start(t, 8)
	c.Write([]byte("ECHO 12345"))                  // 10 bytes, over the limit: no reply
	if got := ask(t, c, "PING"); got != "PONG\n" { // the first reply is for PING, so the big one was dropped
		t.Fatalf("got %q", got)
	}
}
