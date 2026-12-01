package lineproto

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestReadLine(t *testing.T) {
	tests := []struct {
		name, in string
		max      int
		want     string
		err      error
	}{
		{"lf", "PING\n", 16, "PING", nil},
		{"crlf", "PING\r\n", 16, "PING", nil},
		{"exactly max", "12345\n", 5, "12345", nil},
		{"over max with newline", "123456\n", 5, "", ErrLineTooLong},
		{"over max no newline", strings.Repeat("a", 64), 5, "", ErrLineTooLong},
		{"empty stream", "", 5, "", io.EOF},
		{"unterminated", "PING", 16, "", io.ErrUnexpectedEOF},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadLine(bufio.NewReaderSize(strings.NewReader(tc.in), 16), tc.max)
			if !errors.Is(err, tc.err) || string(got) != tc.want {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestReadLineSequence(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("a\nb\n"))
	for _, want := range []string{"a", "b"} {
		got, err := ReadLine(r, 8)
		if err != nil || string(got) != want {
			t.Fatalf("got (%q, %v), want %q", got, err, want)
		}
	}
}

func TestRespond(t *testing.T) {
	tests := []struct {
		in, want string
		quit     bool
	}{
		{"PING", "PONG\n", false},
		{"ECHO hello", "hello\n", false},
		{"ECHO", "\n", false},
		{"QUIT", "BYE\n", true},
		{"nope", "ERR unknown command\n", false},
		{"", "ERR unknown command\n", false},
	}
	for _, tc := range tests {
		got, quit := Respond(nil, []byte(tc.in))
		if string(got) != tc.want || quit != tc.quit {
			t.Errorf("Respond(%q) = (%q, %v), want (%q, %v)", tc.in, got, quit, tc.want, tc.quit)
		}
	}
}

func FuzzReadLine(f *testing.F) {
	f.Add("PING\n", 8)
	f.Fuzz(func(t *testing.T, in string, max int) {
		max = max%64 + 1
		if max < 1 {
			max = 1
		}
		r := bufio.NewReaderSize(strings.NewReader(in), 16)
		for {
			line, err := ReadLine(r, max)
			if err != nil {
				return
			}
			if len(line) > max {
				t.Fatalf("line of %d bytes exceeds max %d", len(line), max)
			}
		}
	})
}
