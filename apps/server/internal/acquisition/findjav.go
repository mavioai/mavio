package acquisition

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// FindJAV finds a JAV work by its code through the metadata providers
// giving JAV's metadata, in turn, for a search whose text is a code
// (docs/jav.md §10): the work as a list entry, with its title in the
// language, its cover and its date, marked as a list's are with what the
// server has of it. It returns nil when no provider knows the work, and
// an error only when every provider asked failed.
func (r *Runtime) FindJAV(ctx context.Context, code jav.Code, language string) (*ListedEntry, error) {
	if r.MetadataProviders == nil {
		return nil, nil
	}
	lookup := pluginv1.Lookup_builder{
		Kind: pluginv1.MediaKind_MEDIA_KIND_JAV.Enum(), Name: &code.Display, Code: &code.Display,
		JavSystem: proto.String(string(code.System)), Language: &language,
	}.Build()
	var errs []error
	for _, m := range r.MetadataProviders() {
		if !m.JAV {
			continue
		}
		resp, err := m.Client.GetMetadata(ctx, pluginv1.GetMetadataRequest_builder{Lookup: lookup}.Build())
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			r.logger().WarnContext(ctx, "finding a JAV work", "plugin", m.ID, "code", code.Display, "error", err)
			errs = append(errs, fmt.Errorf("plugin %s: %w", m.ID, err))
			continue
		}
		if !resp.GetFound() {
			continue
		}
		md := resp.GetMetadata()
		ids := map[string]string{}
		for k, v := range md.GetExternalIds() {
			ids[k] = v
		}
		ids[string(core.ProviderCode)] = code.Display
		e := pluginv1.ListEntry_builder{
			Kind: pluginv1.MediaKind_MEDIA_KIND_JAV.Enum(), Name: proto.String(md.GetName()),
			OriginalName: proto.String(md.GetOriginalTitle()), Year: proto.Int32(md.GetProductionYear()),
			ReleaseDate: proto.String(md.GetPremiereDate()), ExternalIds: ids,
		}
		if e.Year == nil || *e.Year == 0 {
			if y, err := strconv.Atoi(firstN(md.GetPremiereDate(), 4)); err == nil {
				e.Year = proto.Int32(int32(y))
			}
		}
		if m.Images != nil {
			images, err := m.Images.GetImages(ctx, pluginv1.GetImagesRequest_builder{Lookup: lookup}.Build())
			if err != nil {
				r.logger().WarnContext(ctx, "finding a JAV work's cover", "plugin", m.ID, "code", code.Display, "error", err)
			} else {
				e.ImageUrl = proto.String(cover(images.GetImages()))
			}
		}
		le := ListedEntry{Entry: e.Build()}
		if err := r.markJAV(ctx, &le); err != nil {
			return nil, err
		}
		return &le, nil
	}
	return nil, errors.Join(errs...)
}

// cover returns the URL of a work's landscape cover, its best backdrop,
// else its poster, as the cards of lists show them; "" for none.
func cover(images []*pluginv1.RemoteImage) string {
	var best *pluginv1.RemoteImage
	for _, kind := range []pluginv1.ImageKind{pluginv1.ImageKind_IMAGE_KIND_BACKDROP, pluginv1.ImageKind_IMAGE_KIND_PRIMARY} {
		for _, img := range images {
			if img.GetKind() == kind && img.GetUrl() != "" && (best == nil || img.GetScore() > best.GetScore()) {
				best = img
			}
		}
		if best != nil {
			return best.GetUrl()
		}
	}
	return ""
}

func firstN(s string, n int) string {
	if len(s) < n {
		return s
	}
	return s[:n]
}
