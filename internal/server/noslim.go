//go:build !slim

package server

// slim: see slim.go.
const slim = false

func isKept(string) bool { return true }

func exampleWanted(string) bool { return true }
