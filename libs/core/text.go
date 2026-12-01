package core

import (
	"errors"
	"strings"
)

// Text is a message people read, named by the key of one of the strings of
// libs/design and its arguments, so that whoever shows it formats it in the
// reader's language.
type Text struct {
	Key  string
	Args map[string]string
}

// NewText returns the text of the string key; args are pairs of an
// argument's name and its value.
func NewText(key string, args ...string) Text {
	t := Text{Key: key}
	if len(args) > 0 {
		t.Args = make(map[string]string, len(args)/2)
		for i := 0; i+1 < len(args); i += 2 {
			t.Args[args[i]] = args[i+1]
		}
	}
	return t
}

// Fill returns english, the English of the text's string, with {name}
// in place of each argument's value.
func (t Text) Fill(english string) string {
	if len(t.Args) == 0 {
		return english
	}
	pairs := make([]string, 0, 2*len(t.Args))
	for name, value := range t.Args {
		pairs = append(pairs, "{"+name+"}", value)
	}
	return strings.NewReplacer(pairs...).Replace(english)
}

// ExplainedError is an error with the text people read of it. Its message
// is the wrapped error's, for logs; errors.Is and errors.As see through it.
type ExplainedError struct {
	Err  error
	Text Text
}

// Error returns the wrapped error's message.
func (e *ExplainedError) Error() string { return e.Err.Error() }

// Unwrap returns the wrapped error.
func (e *ExplainedError) Unwrap() error { return e.Err }

// Explain wraps err with the text of the string key, args being pairs of
// an argument's name and its value; nil when err is nil.
func Explain(err error, key string, args ...string) error {
	if err == nil {
		return nil
	}
	return &ExplainedError{Err: err, Text: NewText(key, args...)}
}

// TextError returns an error whose text is the string key, english being
// its English with {name} for each argument, and args pairs of an
// argument's name and its value; its message is english filled in.
func TextError(key, english string, args ...string) error {
	t := NewText(key, args...)
	return &ExplainedError{Err: errors.New(t.Fill(english)), Text: t}
}

// TextOf returns the text people read of err: that of the first error its
// chain explains, following the first of joined errors; false when none
// does.
func TextOf(err error) (Text, bool) {
	var e *ExplainedError
	if errors.As(err, &e) {
		return e.Text, true
	}
	return Text{}, false
}
