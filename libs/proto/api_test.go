package proto_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/assistant/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/auth/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/cloud/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/hub/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/storage/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	_ "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
)

func mavioFiles(t *testing.T, includePlugin bool) []protoreflect.FileDescriptor {
	t.Helper()
	var files []protoreflect.FileDescriptor
	protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		p := fd.Path()
		if !strings.HasPrefix(p, "mavio/") || strings.HasPrefix(p, "mavio/intent/") {
			return true
		}
		if !includePlugin && strings.HasPrefix(p, "mavio/plugin/") {
			return true
		}
		files = append(files, fd)
		return true
	})
	slices.SortFunc(files, func(a, b protoreflect.FileDescriptor) int { return strings.Compare(a.Path(), b.Path()) })
	return files
}

func TestEverySourceFileIsRegistered(t *testing.T) {
	var sources []string
	err := filepath.WalkDir("mavio", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".proto") {
			return err
		}
		slashed := filepath.ToSlash(path)
		if strings.HasPrefix(slashed, "mavio/intent/") {
			return nil
		}
		sources = append(sources, slashed)
		return nil
	})
	if err != nil {
		t.Fatalf("walk mavio: %v", err)
	}
	var registered []string
	for _, fd := range mavioFiles(t, true) {
		registered = append(registered, fd.Path())
	}
	slices.Sort(sources)
	if !slices.Equal(registered, sources) {
		t.Errorf("registered files = %v, want = %v", registered, sources)
	}
}

var pathParamRE = regexp.MustCompile(`\{([^}=]+)(?:=[^}]*)?\}`)

func httpVerbAndPath(rule *annotations.HttpRule) (verb, path string) {
	switch p := rule.GetPattern().(type) {
	case *annotations.HttpRule_Get:
		return "GET", p.Get
	case *annotations.HttpRule_Post:
		return "POST", p.Post
	case *annotations.HttpRule_Put:
		return "PUT", p.Put
	case *annotations.HttpRule_Patch:
		return "PATCH", p.Patch
	case *annotations.HttpRule_Delete:
		return "DELETE", p.Delete
	default:
		return "", ""
	}
}

func hasFieldPath(md protoreflect.MessageDescriptor, fieldPath string) bool {
	cur := md
	parts := strings.Split(fieldPath, ".")
	for i, part := range parts {
		fd := cur.Fields().ByName(protoreflect.Name(part))
		if fd == nil {
			return false
		}
		if i < len(parts)-1 {
			if fd.Kind() != protoreflect.MessageKind || fd.IsList() || fd.IsMap() {
				return false
			}
			cur = fd.Message()
		}
	}
	return true
}

func TestEveryUnaryRPCHasValidHTTPAnnotation(t *testing.T) {
	seen := map[string]string{}
	for _, fd := range mavioFiles(t, false) {
		isCloud := strings.HasPrefix(fd.Path(), "mavio/cloud/")
		for i := range fd.Services().Len() {
			sd := fd.Services().Get(i)
			for j := range sd.Methods().Len() {
				md := sd.Methods().Get(j)
				rule, _ := proto.GetExtension(md.Options(), annotations.E_Http).(*annotations.HttpRule)
				if md.IsStreamingClient() || md.IsStreamingServer() {
					if rule != nil {
						t.Errorf("%s: streaming RPC has google.api.http = %v, want = none", md.FullName(), rule)
					}
					continue
				}
				if rule == nil || rule.GetPattern() == nil {
					t.Errorf("%s: google.api.http = none, want = a binding", md.FullName())
					continue
				}
				verb, path := httpVerbAndPath(rule)
				if verb == "" || path == "" {
					t.Errorf("%s: unsupported http pattern %T", md.FullName(), rule.GetPattern())
					continue
				}
				wantPrefix := "/v1/"
				if isCloud {
					wantPrefix = "/v1/cloud/"
				}
				if !strings.HasPrefix(path, wantPrefix) {
					t.Errorf("%s: path = %q, want prefix %q", md.FullName(), path, wantPrefix)
				}
				if (verb == "GET" || verb == "DELETE") && rule.GetBody() != "" {
					t.Errorf("%s: %s %s has body %q, want empty", md.FullName(), verb, path, rule.GetBody())
				}
				for _, m := range pathParamRE.FindAllStringSubmatch(path, -1) {
					if !hasFieldPath(md.Input(), m[1]) {
						t.Errorf("%s: path param {%s} not found on %s", md.FullName(), m[1], md.Input().FullName())
					}
				}
				norm := verb + " " + pathParamRE.ReplaceAllString(path, "{}")
				if prev, dup := seen[norm]; dup {
					t.Errorf("%s: route %q collides with %s", md.FullName(), norm, prev)
				}
				seen[norm] = string(md.FullName())
			}
		}
	}
}

func TestPluginServicesHaveNoHTTPAnnotation(t *testing.T) {
	for _, fd := range mavioFiles(t, true) {
		if !strings.HasPrefix(fd.Path(), "mavio/plugin/") {
			continue
		}
		for i := range fd.Services().Len() {
			sd := fd.Services().Get(i)
			for j := range sd.Methods().Len() {
				md := sd.Methods().Get(j)
				if rule, _ := proto.GetExtension(md.Options(), annotations.E_Http).(*annotations.HttpRule); rule != nil {
					t.Errorf("%s: plugin RPC must not expose google.api.http", md.FullName())
				}
			}
		}
	}
}

func TestOpenAPIConfigCoversAllPublicServerPackages(t *testing.T) {
	data, err := os.ReadFile("buf.gen.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(data)
	seen := map[string]bool{}
	for _, fd := range mavioFiles(t, false) {
		if strings.HasPrefix(fd.Path(), "mavio/cloud/") || fd.Services().Len() == 0 {
			continue
		}
		pkg := string(fd.Package())
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		want := "services=" + pkg + ".*"
		if !strings.Contains(cfg, want) {
			t.Errorf("buf.gen.yaml missing %q", want)
		}
	}
}
