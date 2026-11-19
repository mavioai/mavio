package dmm

import (
	"context"
	"encoding/json"
	"testing"
)

func TestList(t *testing.T) {
	var sent map[string]any
	f := &fake{reply: func(body []byte) (int, []byte) {
		var p struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.Unmarshal(body, &p)
		if p.Query != ListQuery {
			return 400, nil
		}
		sent = p.Variables
		return 200, mustJSON(map[string]any{"data": map[string]any{"legacySearchPPV": map[string]any{"result": map[string]any{
			"contents": []any{
				map[string]any{"id": "ssis00057", "title": "x", "deliveryStartAt": "2021-05-06T15:00:00Z", "packageImage": map[string]any{"largeUrl": "https://p/ssis00057pl.jpg"}},
				nil,
				map[string]any{"id": "", "title": "no id"},
				map[string]any{"id": "midv00012", "title": "y", "packageImage": nil},
			},
			"pageInfo": map[string]any{"hasNext": true},
		}}}})
	}}
	got, more, err := List(context.Background(), f.session(), SortNewest, FilterActress, "1062909", 50, 50)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	eq(t, "listed", got, []Listed{
		{CID: "ssis00057", Title: "x", ReleaseDate: "2021-05-07", Cover: "https://p/ssis00057pl.jpg"},
		{CID: "midv00012", Title: "y"},
	})
	eq(t, "more", more, true)
	eq(t, "variables", sent, map[string]any{
		"limit": float64(50), "offset": float64(50), "sort": SortNewest,
		"filter": map[string]any{"actressIds": map[string]any{"ids": []any{map[string]any{"id": "1062909"}}}},
	})

	if _, _, err := List(context.Background(), f.session(), SortBestSelling, "", "", 0, 50); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if _, ok := sent["filter"]; ok {
		t.Errorf("filter: got = %v, want = none", sent["filter"])
	}

	f = &fake{reply: func([]byte) (int, []byte) { return 200, []byte(`{"data": {"legacySearchPPV": null}}`) }}
	if _, _, err := List(context.Background(), f.session(), SortNewest, "", "", 0, 50); err == nil {
		t.Error("null result: got = nil, want = an error")
	}
}
