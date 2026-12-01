package rpc

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"golang.org/x/text/language"

	"github.com/mavioai/mavio/libs/core"
	design "github.com/mavioai/mavio/libs/design/gen/go"
)

// callerLocale returns the locale of the strings (libs/design) that best
// matches the languages the caller reads; the source locale when it names
// none.
func callerLocale(ctx context.Context) string {
	return matchLocale(wantedLanguages(ctx))
}

// localeOf returns the locale of the strings that best matches the
// languages of an Accept-Language header.
func localeOf(header http.Header) string {
	tags, _, err := language.ParseAcceptLanguage(header.Get("Accept-Language"))
	if err != nil {
		return design.SourceLocale
	}
	return matchLocale(tags)
}

func matchLocale(tags []language.Tag) string {
	if len(tags) == 0 {
		return design.SourceLocale
	}
	preferred := make([]string, len(tags))
	for i, t := range tags {
		preferred[i] = t.String()
	}
	return design.Match(preferred...)
}

// formatText returns a text in locale; english, its English filled in,
// when it names no string or the strings lack it.
func formatText(locale string, t core.Text, english string) string {
	if t.Key == "" {
		return english
	}
	args := make(map[string]any, len(t.Args))
	for k, v := range t.Args {
		args[k] = v
	}
	if s := design.Format(locale, t.Key, args); s != t.Key {
		return s
	}
	return english
}

// explainError returns what people read of err in locale: the texts of
// the errors that explain it, those of joined errors one per line; false
// when none does.
func explainError(locale string, err error) (string, bool) {
	switch e := err.(type) { //nolint:errorlint // walks the chain itself
	case *core.ExplainedError:
		return formatText(locale, e.Text, e.Error()), true
	case interface{ Unwrap() []error }:
		var msgs []string
		for _, inner := range e.Unwrap() {
			if msg, ok := explainError(locale, inner); ok {
				msgs = append(msgs, msg)
			}
		}
		return strings.Join(msgs, "\n"), len(msgs) > 0
	case interface{ Unwrap() error }:
		return explainError(locale, e.Unwrap())
	}
	return "", false
}

// errorTexts returns the texts of errors people read in locale.
func errorTexts(locale string, errs []error) []string {
	out := make([]string, len(errs))
	for i, err := range errs {
		msg, ok := explainError(locale, err)
		if !ok {
			msg = err.Error()
		}
		out[i] = msg
	}
	return out
}

// NewTextInterceptor gives the errors handlers return the messages people
// read in the caller's language, where an error the strings explain is
// in their chain (core.ExplainedError); the code and details stay.
func NewTextInterceptor() connect.Interceptor { return textInterceptor{} }

type textInterceptor struct{}

// WrapUnary implements connect.Interceptor.
func (textInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		res, err := next(ctx, req)
		if err != nil && !req.Spec().IsClient {
			err = withText(localeOf(req.Header()), err)
		}
		return res, err
	}
}

// WrapStreamingClient implements connect.Interceptor.
func (textInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

// WrapStreamingHandler implements connect.Interceptor.
func (textInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		if err := next(ctx, conn); err != nil {
			return withText(localeOf(conn.RequestHeader()), err)
		}
		return nil
	}
}

// withText returns err with the message people read of it in locale; err
// itself when nothing explains it.
func withText(locale string, err error) error {
	msg, ok := explainError(locale, err)
	if !ok {
		return err
	}
	code := connect.CodeUnknown
	var ce *connect.Error
	if errors.As(err, &ce) {
		code = ce.Code()
	}
	out := connect.NewError(code, errors.New(msg))
	if ce != nil {
		for _, d := range ce.Details() {
			out.AddDetail(d)
		}
		for k, v := range ce.Meta() {
			out.Meta()[k] = v
		}
	}
	return out
}
