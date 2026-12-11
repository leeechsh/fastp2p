package main

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var versionFile string

var productLabel = "FastPeer " + strings.TrimSpace(versionFile)
