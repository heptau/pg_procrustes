package lsp

import (
	"bufio"
	"strings"
	"testing"
)

func TestReadFrameRejectsHugeContentLength(t *testing.T) {
	in := "Content-Length: 99999999999999\r\n\r\n{}"
	if _, err := readFrame(bufio.NewReader(strings.NewReader(in))); err == nil {
		t.Fatal("a Content-Length above the limit must be an error, not an allocation")
	}
}

func TestReadFrameTruncatedBody(t *testing.T) {
	in := "Content-Length: 100\r\n\r\n{}"
	if _, err := readFrame(bufio.NewReader(strings.NewReader(in))); err == nil {
		t.Fatal("a body shorter than Content-Length must be an error")
	}
}

func TestReadFrameOK(t *testing.T) {
	body, err := readFrame(bufio.NewReader(strings.NewReader("Content-Length: 2\r\n\r\n{}")))
	if err != nil || string(body) != "{}" {
		t.Fatalf("got %q, %v", body, err)
	}
}
