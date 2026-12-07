package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivateCredentialPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("relay deployment requires Unix file permissions")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "credential")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := readPrivate(file); err != nil || string(b) != "fixture" {
		t.Fatal("private credential was not loaded")
	}
	if err := os.Chmod(file, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := readPrivate(file); err == nil {
		t.Fatal("loaded a group-readable private credential")
	}
	if _, err := readPrivate(dir); err == nil {
		t.Fatal("accepted nonregular credential file")
	}
}
