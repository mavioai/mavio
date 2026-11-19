package dmm

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// ListQuery is the query of a page of DMM's catalog, filtered and sorted.
const ListQuery = "query MavioList($limit: Int!, $offset: Int, $sort: ContentSearchPPVSort!, $filter: ContentSearchPPVFilterInput)" +
	" { legacySearchPPV(limit: $limit, offset: $offset, sort: $sort, filter: $filter)" +
	" { result { contents { id title deliveryStartAt packageImage { largeUrl } } pageInfo { hasNext } } } }"

// The orders of a list.
const (
	// SortNewest lists the newest deliveries first, those announced
	// included.
	SortNewest = "DELIVERY_START_DATE"
	// SortBestSelling lists the best sellers first.
	SortBestSelling = "SALES_RANK_SCORE"
)

// The filters of a list, by the kind of ID they take.
const (
	FilterActress = "actressIds"
	FilterMaker   = "makerIds"
	FilterLabel   = "labelIds"
)

// Listed is a work of a list.
type Listed struct {
	CID   string
	Title string
	// ReleaseDate is the delivery's ISO 8601 calendar date in Japan.
	ReleaseDate string
	Cover       string
}

// List returns a page of the catalog in an order, of the works whose IDs
// of a filter include id, or of every work when filter is empty, and
// whether there are more.
func List(ctx context.Context, ss *source.Session, sort, filter, id string, offset, limit int) ([]Listed, bool, error) {
	vars := map[string]any{"limit": limit, "offset": offset, "sort": sort}
	if filter != "" {
		vars["filter"] = map[string]any{filter: map[string]any{"ids": []map[string]string{{"id": id}}}}
	}
	body, err := json.Marshal(map[string]any{"query": ListQuery, "variables": vars})
	if err != nil {
		return nil, false, err
	}
	data, err := graphql(ctx, ss, body)
	if err != nil {
		return nil, false, err
	}
	var result struct {
		Result *struct {
			Contents []*struct {
				ID              text `json:"id"`
				Title           text `json:"title"`
				DeliveryStartAt text `json:"deliveryStartAt"`
				PackageImage    *struct {
					LargeURL text `json:"largeUrl"`
				} `json:"packageImage"`
			} `json:"contents"`
			PageInfo *struct {
				HasNext bool `json:"hasNext"`
			} `json:"pageInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data["legacySearchPPV"], &result); err != nil || result.Result == nil {
		return nil, false, source.Fail(source.ReasonParse, "DMM did not return a list")
	}
	var out []Listed
	for _, c := range result.Result.Contents {
		if c == nil || c.ID == "" {
			continue
		}
		l := Listed{CID: string(c.ID), Title: string(c.Title)}
		if t, err := time.Parse(time.RFC3339, string(c.DeliveryStartAt)); err == nil {
			l.ReleaseDate = t.In(jst).Format(time.DateOnly)
		}
		if c.PackageImage != nil {
			l.Cover = string(c.PackageImage.LargeURL)
		}
		out = append(out, l)
	}
	more := result.Result.PageInfo != nil && result.Result.PageInfo.HasNext
	return out, more, nil
}
