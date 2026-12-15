// Package web embeds the dashboard and browser bootstrap static assets.
package web

import "embed"

//go:embed assets/* assets/bootstrap/* templates/*
var FS embed.FS
