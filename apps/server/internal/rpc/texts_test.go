package rpc

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/libs/core"
	design "github.com/mavioai/mavio/libs/design/gen/go"
)

func TestWithText(t *testing.T) {
	explained := core.Explain(fmt.Errorf("%w: folder %q is not absolute", core.ErrInvalid, "x"), "serverError.import.folderNotAbsolute", "folder", "x")
	joined := fmt.Errorf("%w: %w", core.ErrConflict, errors.Join(
		core.TextError("rejection.import.noFreeSpace", "Not enough free space"),
		core.TextError("rejection.import.noAudio", "No audio tracks detected")))
	for _, tt := range []struct {
		name     string
		language string
		err      error
		code     connect.Code
		want     string
	}{
		{name: "Chinese", language: "zh-CN,zh;q=0.9", err: connect.NewError(connect.CodeInvalidArgument, explained.Error()).WithCause(explained), code: connect.CodeInvalidArgument, want: "“x”不是绝对路径"},
		{name: "English", language: "en-US", err: connect.NewError(connect.CodeInvalidArgument, explained.Error()).WithCause(explained), code: connect.CodeInvalidArgument, want: "“x” is not an absolute path"},
		{name: "no language", err: connect.NewError(connect.CodeInvalidArgument, explained.Error()).WithCause(explained), code: connect.CodeInvalidArgument, want: "“x” is not an absolute path"},
		{name: "joined", language: "zh-Hans", err: connect.NewError(connect.CodeAlreadyExists, joined.Error()).WithCause(joined), code: connect.CodeAlreadyExists, want: "剩余空间不足\n未检测到音轨"},
		{name: "unexplained", language: "zh-CN", err: connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound), code: connect.CodeNotFound, want: "not found"},
		{name: "internal", language: "zh-CN", err: connectError(t.Context(), core.Explain(errors.New("token invalid"), "serverError.subtitle.saveFailed")), code: connect.CodeInternal, want: "无法把字幕保存到媒体库的存储，详情见服务器日志"},
		{name: "internal unexplained", language: "zh-CN", err: connectError(t.Context(), errors.New("token invalid")), code: connect.CodeInternal, want: "internal error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var ce *connect.Error
			if !errors.As(withText(localeOf(tt.language), tt.err), &ce) {
				t.Fatalf("withText() is not a Connect error")
			}
			if ce.Code() != tt.code || ce.Message() != tt.want {
				t.Errorf("withText() = %v %q, want = %v %q", ce.Code(), ce.Message(), tt.code, tt.want)
			}
		})
	}
}

// textKeys are the keys of the strings the sources of dir name: those of
// core.Text, core.TextError and core.Explain, of rejections
// (acquire.Reject) and of the imports' warnings.
func textKeys(t *testing.T, dir string) map[string]string {
	t.Helper()
	literal := regexp.MustCompile(`"((?:rejection|serverError)\.[a-zA-Z.]+[a-zA-Z])"`)
	rejection := regexp.MustCompile(`\b[Rr]eject\([a-zA-Z.]+, "([a-zA-Z.]*[a-zA-Z])"`)
	warning := regexp.MustCompile(`\bwarning\{"([a-zA-Z]+)"`)
	keys := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range literal.FindAllStringSubmatch(string(src), -1) {
			keys[m[1]] = path
		}
		for _, m := range rejection.FindAllStringSubmatch(string(src), -1) {
			keys["rejection."+m[1]] = path
		}
		for _, m := range warning.FindAllStringSubmatch(string(src), -1) {
			keys["rejection.import."+m[1]] = path
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// TestTextKeys checks that the strings have every text the server and
// the decision engine name.
func TestTextKeys(t *testing.T) {
	keys := textKeys(t, "../../../../libs/acquire")
	for k, v := range textKeys(t, "..") {
		keys[k] = v
	}
	// The keys built from a target's kind and from the history's events.
	for _, target := range []string{"movie", "series"} {
		for _, k := range []string{"usenetDisabled", "torrentDisabled", "edonkeyDisabled", "noMatchingTag", "notMonitored", "minimumAgeDelayPushed", "wrongTarget"} {
			keys["rejection."+k+"."+target] = "specs.go"
		}
	}
	for _, event := range []string{"historyRecent", "historyCdhDisabled"} {
		for _, k := range []string{"HigherPreference", "HigherRevision", "QualityCutoffMet", "CustomFormatCutoffMet", "CustomFormatScore", "CustomFormatScoreIncrement", "UpgradesNotAllowed"} {
			keys["rejection."+event+k] = "specs.go"
		}
	}
	if len(keys) < 100 {
		t.Fatalf("found %d keys, want = the sources' keys", len(keys))
	}
	for key, path := range keys {
		if got := design.Format(design.SourceLocale, key, nil); got == key {
			t.Errorf("%s: the strings lack %s", path, key)
		}
	}
}

// TestConnectErrorHides checks that an internal error the strings explain
// answers with its text only, not the message of what failed.
func TestConnectErrorHides(t *testing.T) {
	err := connectError(t.Context(), core.Explain(errors.New("token invalid: sig invalid"), "serverError.subtitle.saveFailed"))
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("connectError() is not a Connect error")
	}
	if strings.Contains(ce.Message(), "token") {
		t.Errorf("connectError() = %q, want = no cause", ce.Message())
	}
}
