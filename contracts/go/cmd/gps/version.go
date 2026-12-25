package main

// Set at build time with -ldflags -X main.<name>=<value> (DL-41).
var (
	version   = "dev"
	commit    = "none"
	buildDate = "none"
)
