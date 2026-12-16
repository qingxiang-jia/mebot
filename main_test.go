package main

import (
	"os"
	"testing"
)

// TestMain keeps every test away from the real state directory: an app
// with a project and settings saves both, and a test that forgets to point
// HOME and XDG_STATE_HOME elsewhere would overwrite the user's settings.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "mebot-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", dir)
	os.Setenv("XDG_STATE_HOME", dir+"/state")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
