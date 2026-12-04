package main

import (
	"context"
	"errors"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// GetRatings tells Douban's rating of a movie or series and its number of
// votes, the subject found by its douban ID, else its IMDb ID, else its
// name and year.
func (p *plugin) GetRatings(ctx context.Context, req *pluginv1.GetRatingsRequest) (*pluginv1.GetRatingsResponse, error) {
	l := pluginv1.Lookup_builder{
		Kind: req.GetMediaKind().Enum(), Name: proto.String(req.GetName()), Year: proto.Int32(req.GetYear()),
		ExternalIds: req.GetExternalIds(),
	}.Build()
	s, err := p.subjectOf(ctx, l)
	if errors.Is(err, errNotFound) {
		return &pluginv1.GetRatingsResponse{}, nil
	}
	if err != nil {
		return nil, err
	}
	if s.Rating == nil || s.Rating.Value <= 0 {
		return &pluginv1.GetRatingsResponse{}, nil
	}
	return pluginv1.GetRatingsResponse_builder{Ratings: []*pluginv1.Rating{pluginv1.Rating_builder{
		Source: pluginv1.RatingSource_RATING_SOURCE_DOUBAN.Enum(), Score: proto.Float64(s.Rating.Value), Votes: proto.Int64(s.Rating.Count),
		Url: proto.String(pageURL(string(s.ID))),
	}.Build()}}.Build(), nil
}
