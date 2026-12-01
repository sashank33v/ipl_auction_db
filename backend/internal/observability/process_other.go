//go:build !linux

package observability

func processSamples() []sample { return nil }
