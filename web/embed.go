package web

import "embed"

//go:embed themes/anatole
var Themes embed.FS

// Admin is the compiled halo-admin 1.6 SPA, served unchanged.
//
//go:embed admin
var Admin embed.FS
