package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestReadCiteEventsDeliversCommandAndFocus(t *testing.T) {
	stream := strings.NewReader("" +
		"data: {\"type\":\"command\",\"transaction\":\"one\",\"command\":\"addEditCitation\",\"documentId\":\"doc\",\"client\":\"word-mac\"}\n\n" +
		"data: {\"type\":\"focus\"}\n\n" +
		"data: {\"type\":\"aborted\",\"transaction\":\"one\"}\n\n")
	var got []citeEvent
	if err := readCiteEvents(stream, func(event citeEvent) {
		got = append(got, event)
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d events", len(got))
	}
	if got[0].Type != "command" || got[0].Transaction != "one" || got[0].Command != "addEditCitation" {
		t.Fatalf("command %+v", got[0])
	}
	if got[1].Type != "focus" {
		t.Fatalf("focus %+v", got[1])
	}
	if got[2].Type != "aborted" || got[2].Transaction != "one" {
		t.Fatalf("aborted %+v", got[2])
	}
}

func TestReadCiteEventsIgnoresBrokenPayload(t *testing.T) {
	stream := strings.NewReader("data: {not json}\n\ndata: {\"type\":\"focus\"}\n\n")
	var got []citeEvent
	if err := readCiteEvents(stream, func(event citeEvent) {
		got = append(got, event)
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Type != "focus" {
		t.Fatalf("%+v", got)
	}
}

func TestCitationFinishPostsActivateAndError(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.WriteHeader(http.StatusOK)
	})
	local := &localServer{url: "http://127.0.0.1", token: "secret", client: &http.Client{Transport: handlerTransport{handler}}}
	service := &citationService{server: local}
	if err := service.finish("tx-1", "cancelled"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/cite/transactions/tx-1/complete" {
		t.Fatalf("path %s", gotPath)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth %s", gotAuth)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(gotBody), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["activate"] != true || payload["error"] != "cancelled" {
		t.Fatalf("body %s", gotBody)
	}
}
