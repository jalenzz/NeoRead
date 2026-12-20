package main

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type neoReadLinkTarget struct {
	ID         string `json:"id"`
	Annotation string `json:"annotation,omitempty"`
	Page       int    `json:"page,omitempty"`
}

var linkID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func parseNeoReadLink(raw string) *neoReadLinkTarget {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	if strings.ToLower(parsed.Scheme) != "neoread" {
		return nil
	}
	action := parsed.Host
	if action == "" {
		action = strings.TrimPrefix(parsed.Path, "/")
	}
	if action != "open" {
		return nil
	}
	id := parsed.Query().Get("id")
	if !linkID.MatchString(id) {
		return nil
	}
	target := &neoReadLinkTarget{ID: id}
	if annotation := parsed.Query().Get("annotation"); linkID.MatchString(annotation) {
		target.Annotation = annotation
	}
	if page, err := strconv.Atoi(parsed.Query().Get("page")); err == nil && page > 0 && page < 100000 {
		target.Page = page
	}
	return target
}
