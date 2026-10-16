//go:build !windows

package main

// runGUI on non-Windows: fall back to autoStart + standard flow.
func runGUI(port int, dbPath, certPath, keyPath string) {
	// Not supported; caller should use autoStart instead.
}
