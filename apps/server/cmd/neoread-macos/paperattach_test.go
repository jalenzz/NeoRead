package main

import "testing"

func TestCacheAttachmentNameKeepsSafeExtension(t *testing.T) {
	if got := cacheAttachmentName("实验 补充.pdf"); got != "实验 补充.pdf" {
		t.Fatalf("%s", got)
	}
	if got := cacheAttachmentName("../etc/passwd"); got != ".._etc_passwd" {
		t.Fatalf("%s", got)
	}
}

func TestPaperAttachmentRejectsInvalidIDs(t *testing.T) {
	if _, err := openPaperAttachment(nil, t.TempDir(), "../x", "a", func(string) error { return nil }); err == nil {
		t.Fatal("expected invalid document")
	}
}
