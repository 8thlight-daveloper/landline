//go:build windows

package main

import "io"

func runNavigator(command string, _ []string, _, stderr io.Writer) int {
	return fail(stderr, "landline: "+command+" is not supported on Windows", 1)
}
