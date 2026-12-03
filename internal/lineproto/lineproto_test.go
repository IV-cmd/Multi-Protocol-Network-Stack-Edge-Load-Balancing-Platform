package lineproto

import "testing"

func TestReply(t *testing.T) {
	tests := []struct {
		line, want string
		quit       bool
	}{
		{"PING", "PONG\n", false},
		{"ECHO hello", "hello\n", false},
		{"ECHO", "\n", false},
		{"QUIT", "BYE\n", true},
		{"", "ERR unknown command\n", false},
		{"nope", "ERR unknown command\n", false},
	}
	for _, tc := range tests {
		got, quit := Reply(tc.line)
		if got != tc.want || quit != tc.quit {
			t.Errorf("Reply(%q) = (%q, %v), want (%q, %v)", tc.line, got, quit, tc.want, tc.quit)
		}
	}
}
