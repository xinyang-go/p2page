package server

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"p2page/internal/protocol"
)

// Config holds server runtime configuration.
type Config struct {
	Listen            string
	Domain            string
	PublicScheme      string
	PublicPort        string
	DataDir           string
	AdminUsername     string
	AdminPassword     string
	AdminDisplayName  string
	BuiltinICE        []protocol.IceServer
	Version           string
	TrustProxyHeaders bool
}

// Normalize fills defaults and validates the configuration.
func (c *Config) Normalize() error {
	c.Domain = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(c.Domain, ".")))
	if c.Domain == "" {
		return fmt.Errorf("domain must not be empty")
	}
	if strings.ContainsAny(c.Domain, "/: \t\r\n") {
		return fmt.Errorf("invalid domain %q", c.Domain)
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8000"
	}
	c.PublicScheme = strings.ToLower(strings.TrimSpace(c.PublicScheme))
	if c.PublicScheme == "" {
		c.PublicScheme = "https"
	}
	if c.PublicScheme != "http" && c.PublicScheme != "https" {
		return fmt.Errorf("public scheme must be http or https")
	}
	c.PublicPort = strings.TrimSpace(c.PublicPort)
	if c.PublicPort != "" {
		if p, err := net.LookupPort("tcp", c.PublicPort); err != nil || p <= 0 || p > 65535 {
			return fmt.Errorf("invalid public port %q", c.PublicPort)
		}
	}
	c.AdminUsername = strings.ToLower(strings.TrimSpace(c.AdminUsername))
	if c.AdminUsername == "" {
		c.AdminUsername = "admin"
	}
	c.AdminDisplayName = strings.TrimSpace(c.AdminDisplayName)
	if c.AdminDisplayName == "" {
		c.AdminDisplayName = "Administrator"
	}
	if len(c.BuiltinICE) == 0 {
		c.BuiltinICE = protocol.DefaultICEServers()
	}
	if c.Version == "" {
		c.Version = "dev"
	}
	return nil
}

// AppURL returns the public URL of an app (without trailing slash).
func (c *Config) AppURL(appname, username string) string {
	return c.PublicScheme + "://" + appname + "-" + username + "." + c.hostWithPort()
}

func (c *Config) hostWithPort() string {
	if c.PublicPort == "" {
		return c.Domain
	}
	if (c.PublicScheme == "http" && c.PublicPort == "80") || (c.PublicScheme == "https" && c.PublicPort == "443") {
		return c.Domain
	}
	return c.Domain + ":" + c.PublicPort
}

// PublicURL returns the dashboard origin.
func (c *Config) PublicURL() string {
	return c.PublicScheme + "://" + c.hostWithPort()
}

// LoginURL builds a dashboard login link that returns to next after login.
func (c *Config) LoginURL(next string) string {
	u := c.PublicURL() + "/login"
	if next != "" {
		u += "?next=" + url.QueryEscape(next)
	}
	return u
}
