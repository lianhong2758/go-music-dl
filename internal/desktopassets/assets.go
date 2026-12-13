// Package desktopassets embeds the same lyrics UI used by the Rust desktop shell.
package desktopassets

import _ "embed"

//go:embed lyrics.html
var LyricsHTML string

//go:embed lyrics_bridge.js
var LyricsBridge string
