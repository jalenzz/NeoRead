package main

import "testing"

func TestCloseMenuAcceleratorYieldsToDocumentTabs(t *testing.T) {
	if closeMenuAccelerator(true) != "" {
		t.Fatal("active document tabs should take Cmd+W")
	}
	if closeMenuAccelerator(false) != "CmdOrCtrl+W" {
		t.Fatal("library view should keep the window close shortcut")
	}
}
