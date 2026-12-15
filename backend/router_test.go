package main

import (
	"reflect"
	"testing"
)

func TestAllowedOrigins(t *testing.T) {
	tests := []struct {
		name        string
		frontendURL string
		want        []string
		wantErr     bool
	}{
		{
			name:        "local vite default",
			frontendURL: "http://localhost:5173",
			want:        []string{"http://localhost:5173"},
		},
		{
			name:        "ec2 public ip with trailing slash",
			frontendURL: "http://13.234.56.78/",
			want:        []string{"http://13.234.56.78"},
		},
		{
			name:        "https domain with whitespace",
			frontendURL: "  https://app.eventhub.com  ",
			want:        []string{"https://app.eventhub.com"},
		},
		{
			name:        "empty origin",
			frontendURL: "",
			wantErr:     true,
		},
		{
			name:        "wildcard star",
			frontendURL: "*",
			wantErr:     true,
		},
		{
			name:        "wildcard subdomain",
			frontendURL: "https://*.eventhub.com",
			wantErr:     true,
		},
		{
			name:        "invalid scheme",
			frontendURL: "ftp://eventhub.com",
			wantErr:     true,
		},
		{
			name:        "missing scheme",
			frontendURL: "localhost:5173",
			wantErr:     true,
		},
		{
			name:        "missing hostname",
			frontendURL: "http://",
			wantErr:     true,
		},
		{
			name:        "origin with path",
			frontendURL: "https://app.eventhub.com/app",
			wantErr:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := allowedOrigins(tc.frontendURL)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %v", tc.frontendURL, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.frontendURL, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
