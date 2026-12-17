package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/config"
)

func TestAuthOriginDropsThePathAndKeepsThePort(t *testing.T) {
	tests := []struct {
		name string
		auth config.Auth
		want string
	}{
		{
			"a path and a port",
			config.Auth{
				Issuer:      "https://idp.example",
				RedirectURI: "https://connect.example:8443/api/v1/auth/callback",
			},
			"https://connect.example:8443",
		},
		{"no issuer", config.Auth{RedirectURI: "https://connect.example/cb"}, ""},
		{"a redirect URI that is not absolute", config.Auth{Issuer: "https://idp.example", RedirectURI: "/cb"}, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.auth.Origin())
		})
	}
}
