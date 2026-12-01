package core

import (
	"errors"
	"fmt"
	"maps"
	"testing"
)

func TestExplain(t *testing.T) {
	base := fmt.Errorf("%w: folder %q is not absolute", ErrInvalid, "x")
	err := fmt.Errorf("import: %w", Explain(base, "serverError.folderNotAbsolute", "folder", "x"))
	if got, want := err.Error(), "import: invalid: folder \"x\" is not absolute"; got != want {
		t.Errorf("Error() = %q, want = %q", got, want)
	}
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("errors.Is(err, ErrInvalid) = false, want = true")
	}
	text, ok := TextOf(err)
	if !ok || text.Key != "serverError.folderNotAbsolute" || !maps.Equal(text.Args, map[string]string{"folder": "x"}) {
		t.Errorf("TextOf() = %v, %v, want = the folder's text", text, ok)
	}
	if _, ok := TextOf(base); ok {
		t.Errorf("TextOf(unexplained) = true, want = false")
	}
	if Explain(nil, "k") != nil {
		t.Errorf("Explain(nil) != nil, want = nil")
	}
}

func TestTextFill(t *testing.T) {
	text := NewText("rejection.minimumSeeders", "seeders", "1", "minimum", "5")
	if got, want := text.Fill("Not enough seeders: {seeders}. Minimum seeders: {minimum}"), "Not enough seeders: 1. Minimum seeders: 5"; got != want {
		t.Errorf("Fill() = %q, want = %q", got, want)
	}
}

func TestTextError(t *testing.T) {
	err := TextError("serverError.noFolder", "Folder {folder} was not found", "folder", "/x")
	if got, want := err.Error(), "Folder /x was not found"; got != want {
		t.Errorf("Error() = %q, want = %q", got, want)
	}
	if text, ok := TextOf(err); !ok || text.Key != "serverError.noFolder" || text.Args["folder"] != "/x" {
		t.Errorf("TextOf() = %v, %v, want = the folder's text", text, ok)
	}
}
