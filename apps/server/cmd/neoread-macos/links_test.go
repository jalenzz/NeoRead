package main

import "testing"

func TestParseNeoReadLinkAcceptsOpenTarget(t *testing.T) {
	id := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	got := parseNeoReadLink("neoread://open?id=" + id + "&annotation=" + id + "&page=3")
	if got == nil || got.ID != id || got.Annotation != id || got.Page != 3 {
		t.Fatalf("%+v", got)
	}
}

func TestParseNeoReadLinkRejectsUnsafeTargets(t *testing.T) {
	if parseNeoReadLink("neoread://delete?id=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa") != nil {
		t.Fatal("delete should be rejected")
	}
	if parseNeoReadLink("neoread://open?id=../../etc") != nil {
		t.Fatal("path id should be rejected")
	}
	if parseNeoReadLink("https://example.com") != nil {
		t.Fatal("https should be rejected")
	}
}

func TestTakeLinksDeliversQueuedTargetsOnce(t *testing.T) {
	desktop := newDesktop()
	target := neoReadLinkTarget{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Page: 2}
	desktop.queueLink(target)
	got := desktop.TakeLinks()
	if len(got) != 1 || got[0] != target {
		t.Fatalf("%+v", got)
	}
	if again := desktop.TakeLinks(); len(again) != 0 {
		t.Fatalf("%+v", again)
	}
}
