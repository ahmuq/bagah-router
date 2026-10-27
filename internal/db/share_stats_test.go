package db

import (
	"strings"
	"testing"
)

func TestMaskShareClientIP(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"203.0.113.7", "203.0.113.xxx"},
		{"::ffff:203.0.113.7", "::ffff:203.0.113.xxx"},
		{"2001:db8:1:2:3:4:5:6", "2001:db8:1:2:xxxx"},
		{"", ""},
		{"not-an-ip", "***"},
	}
	for _, tt := range tests {
		if got := maskShareClientIP(tt.in); got != tt.want {
			t.Errorf("maskShareClientIP(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestShareClientType(t *testing.T) {
	tests := []struct {
		ua   string
		want string
	}{
		{"codex-cli/1.2.3", "codex"},
		{"Mozilla/5.0 Claude-Code", "claude"},
		{"opencode/0.9", "opencode"},
		{"curl/8.0", "curl"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := shareClientType(tt.ua); got != tt.want {
			t.Errorf("shareClientType(%q) = %q, want %q", tt.ua, got, tt.want)
		}
	}
	if got := shareClientType(strings.Repeat("x", 80)); len(got) > 24 {
		t.Errorf("long unknown agent not capped: %q", got)
	}
}
