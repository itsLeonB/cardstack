// Package assets keeps the committed Series logos in the worker binary.
package assets

import "embed"

//go:embed series/*.webp
var Series embed.FS
