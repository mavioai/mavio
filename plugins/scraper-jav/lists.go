package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/dmm"
)

// The kinds of lists the plugin provides, all of DMM's catalog: those of
// an actress, a maker or a label take its DMM ID as the "id" parameter.
const (
	listActress = "actress"
	listMaker   = "maker"
	listLabel   = "label"
	listRanking = "ranking"
	listNew     = "new"
)

// The external IDs of the subjects of lists.
const (
	keyActress = "dmm_actress"
	keyMaker   = "dmm_maker"
	keyLabel   = "dmm_label"
)

// listPage is how many works a page of a list has.
const listPage = 50

var (
	// reCompilation marks DMM's compilations: best-ofs and long cuts of
	// earlier works.
	reCompilation = regexp.MustCompile(`(?i)総集編|傑作選|ベスト|BEST|\d+作品`)
	// reVR marks DMM's VR works.
	reVR = regexp.MustCompile(`【VR】`)
)

// ListSources lists the plugin's kinds of lists.
func (p *plugin) ListSources(context.Context, *pluginv1.ListSourcesRequest) (*pluginv1.ListSourcesResponse, error) {
	check := func(name, label, help string) *pluginv1.SettingField {
		return pluginv1.SettingField_builder{
			Name: proto.String(name), Label: proto.String(label), HelpText: proto.String(help),
			Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_CHECKBOX.Enum(), DefaultJson: proto.String("true"),
		}.Build()
	}
	filters := []*pluginv1.SettingField{
		check("exclude_compilations", "Exclude compilations", "Leave out best-ofs and compilations of earlier works"),
		check("exclude_vr", "Exclude VR", "Leave out VR works"),
	}
	id := func(label string) []*pluginv1.SettingField {
		f := pluginv1.SettingField_builder{Name: proto.String("id"), Label: proto.String(label), Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_TEXT.Enum()}.Build()
		return append([]*pluginv1.SettingField{f}, filters...)
	}
	source := func(id, name, description string, subject pluginv1.ListSubject, provider string, params []*pluginv1.SettingField) *pluginv1.ListSource {
		return pluginv1.ListSource_builder{
			Id: proto.String(id), Name: proto.String(name), Description: proto.String(description),
			Kinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_JAV}, Subject: subject.Enum(), SubjectProvider: proto.String(provider), Params: params,
		}.Build()
	}
	person, studio, none := pluginv1.ListSubject_LIST_SUBJECT_PERSON, pluginv1.ListSubject_LIST_SUBJECT_STUDIO, pluginv1.ListSubject_LIST_SUBJECT_NONE
	return pluginv1.ListSourcesResponse_builder{Sources: []*pluginv1.ListSource{
		source(listActress, "Actress's works", "The works of an actress on FANZA, the newest first", person, keyActress, id("FANZA actress ID")),
		source(listMaker, "Maker's works", "The works of a maker on FANZA, the newest first", studio, keyMaker, id("FANZA maker ID")),
		source(listLabel, "Label's works", "The works of a label on FANZA, the newest first", studio, keyLabel, id("FANZA label ID")),
		source(listRanking, "Best sellers", "FANZA's best-selling works", none, "", filters),
		source(listNew, "New releases", "FANZA's newest works, those announced included", none, "", filters),
	}}.Build(), nil
}

// FetchList returns a page of a list: its works with a code, each by the
// code and its cid; the lists are DMM's, unavailable while it is disabled.
func (p *plugin) FetchList(ctx context.Context, req *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	sort, filter := dmm.SortNewest, ""
	switch req.GetSource() {
	case listActress:
		filter = dmm.FilterActress
	case listMaker:
		filter = dmm.FilterMaker
	case listLabel:
		filter = dmm.FilterLabel
	case listRanking:
		sort = dmm.SortBestSelling
	case listNew:
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unknown list %q", req.GetSource()))
	}
	id := param(req, "id")
	if filter != "" && id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("list without a FANZA ID"))
	}
	offset := 0
	if req.GetPage() != "" {
		var err error
		if offset, err = strconv.Atoi(req.GetPage()); err != nil || offset < 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("page %q", req.GetPage()))
		}
	}
	q := p.current()
	if _, ok := q.sites[dmm.Config.Name]; !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("DMM is disabled"))
	}
	listed, more, err := dmm.List(ctx, q.sess, sort, filter, id, offset, listPage)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	noCompilations, noVR := param(req, "exclude_compilations") != "false", param(req, "exclude_vr") != "false"
	out := pluginv1.FetchListResponse_builder{}.Build()
	for _, l := range listed {
		code, ok := jav.FromProduct(l.CID)
		if !ok || noCompilations && reCompilation.MatchString(l.Title) || noVR && reVR.MatchString(l.Title) {
			continue
		}
		e := pluginv1.ListEntry_builder{
			Kind: pluginv1.MediaKind_MEDIA_KIND_JAV.Enum(), Name: proto.String(code.Display + " " + l.Title), OriginalName: proto.String(l.Title),
			ReleaseDate: proto.String(l.ReleaseDate), ImageUrl: proto.String(l.Cover),
			ExternalIds: map[string]string{string(core.ProviderCode): code.Display, "dmm_cid": l.CID},
		}
		if year, err := strconv.Atoi(firstN(l.ReleaseDate, 4)); err == nil {
			e.Year = proto.Int32(int32(year))
		}
		out.SetEntries(append(out.GetEntries(), e.Build()))
	}
	if more {
		out.SetNextPage(strconv.Itoa(offset + listPage))
	}
	return out, nil
}

// param returns a parameter of a list as text.
func param(req *pluginv1.FetchListRequest, name string) string {
	raw := req.GetParamsJson()[name]
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return strings.TrimSpace(raw)
	}
	switch v := v.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}
