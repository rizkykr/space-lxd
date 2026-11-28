package main

import (
	"slices"
	"testing"
)

func TestParseImageChoices(t *testing.T) {
	data := []byte(`[
		{"type":"container","aliases":[{"name":"debian/13"},{"name":"debian/13/cloud"}]},
		{"type":"container","aliases":[{"name":"debian/13"},{"name":""}]},
		{"type":"virtual-machine","aliases":[{"name":"debian/13"}]}
	]`)
	got, err := parseImageChoices("images", data)
	if err != nil {
		t.Fatal(err)
	}
	want := []imageChoice{
		{Alias: "images:debian/13", Type: "container"},
		{Alias: "images:debian/13/cloud", Type: "container"},
		{Alias: "images:debian/13", Type: "virtual-machine"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("choices = %+v, want %+v", got, want)
	}
}
