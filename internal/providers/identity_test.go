package providers

import (
	"testing"
)

func TestIdentityOf(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		data     map[string]any
		wantKind string
		wantVal  string
	}{
		{
			name:     "github numeric user id wins",
			provider: "github",
			data: map[string]any{
				"providerSpecificData": map[string]any{"githubUserId": "12345", "githubLogin": "alice"},
			},
			wantKind: "githubUserId",
			wantVal:  "12345",
		},
		{
			name:     "github falls back to login",
			provider: "github",
			data:     map[string]any{"providerSpecificData": map[string]any{"githubLogin": "alice"}},
			wantKind: "githubLogin",
			wantVal:  "alice",
		},
		{
			name:     "antigravity uses google email",
			provider: "antigravity",
			data:     map[string]any{"email": "user@gmail.com"},
			wantKind: "googleEmail",
			wantVal:  "user@gmail.com",
		},
		{
			name:     "codebuddy uses jwt subject",
			provider: "codebuddy-intl",
			data:     map[string]any{"accessToken": "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLWQifQ.xxx"},
			wantKind: "jwtSubject",
			wantVal:  "user-d",
		},
		{
			name:     "no identity for unknown provider",
			provider: "openai",
			data:     map[string]any{"apiKey": "sk-..."},
			wantKind: "",
			wantVal:  "",
		},
		{
			name:     "nil data has no identity",
			provider: "claude",
			data:     nil,
			wantKind: "",
			wantVal:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IdentityOf(tt.provider, tt.data)
			if got.Kind != tt.wantKind || got.Value != tt.wantVal {
				t.Fatalf("IdentityOf() = %+v, want kind %q value %q", got, tt.wantKind, tt.wantVal)
			}
		})
	}
}

func TestSameIdentity(t *testing.T) {
	tests := []struct {
		name string
		a, b ConnectionIdentity
		want bool
	}{
		{name: "same kind and value", a: ConnectionIdentity{"jwtSubject", "user-1"}, b: ConnectionIdentity{"jwtSubject", "user-1"}, want: true},
		{name: "different value", a: ConnectionIdentity{"jwtSubject", "user-1"}, b: ConnectionIdentity{"jwtSubject", "user-2"}, want: false},
		{name: "different kind", a: ConnectionIdentity{"jwtSubject", "user-1"}, b: ConnectionIdentity{"githubUserId", "user-1"}, want: false},
		{name: "empty kind", a: ConnectionIdentity{"", "user-1"}, b: ConnectionIdentity{"", "user-1"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SameIdentity(tt.a, tt.b); got != tt.want {
				t.Fatalf("SameIdentity() = %v, want %v", got, tt.want)
			}
		})
	}
}
