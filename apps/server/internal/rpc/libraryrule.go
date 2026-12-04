package rpc

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mavioai/mavio/apps/server/internal/requests"
	"github.com/mavioai/mavio/libs/core"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

// LibraryRuleService implements mavio.acquisition.v1.LibraryRuleService.
type LibraryRuleService struct {
	store core.Store
	// requests looks titles up to match them.
	requests *requests.Service
}

var _ acquisitionv1connect.LibraryRuleServiceHandler = (*LibraryRuleService)(nil)

// NewLibraryRuleService returns a LibraryRuleService backed by store,
// matching titles looked up by svc.
func NewLibraryRuleService(store core.Store, svc *requests.Service) *LibraryRuleService {
	return &LibraryRuleService{store: store, requests: svc}
}

// libraryRulePresets are MoviePilot's default categories (category.yaml),
// in its order: the last of each kind holds for every title.
var libraryRulePresets = []core.LibraryRule{
	{Name: "Animated movies", Kind: core.KindMovie, Genres: []string{"tmdb:16"}},
	{Name: "Chinese-language movies", Kind: core.KindMovie, Languages: []string{"zh", "cn", "bo", "za"}},
	{Name: "Other movies", Kind: core.KindMovie},
	{Name: "Chinese animation", Kind: core.KindSeries, Genres: []string{"tmdb:16"}, Countries: []string{"CN", "TW", "HK"}},
	{Name: "Japanese animation", Kind: core.KindSeries, Genres: []string{"tmdb:16"}, Countries: []string{"JP"}},
	{Name: "Documentaries", Kind: core.KindSeries, Genres: []string{"tmdb:99"}},
	{Name: "Children's", Kind: core.KindSeries, Genres: []string{"tmdb:10762"}},
	{Name: "Variety shows", Kind: core.KindSeries, Genres: []string{"tmdb:10764", "tmdb:10767"}},
	{Name: "Chinese series", Kind: core.KindSeries, Countries: []string{"CN", "TW", "HK"}},
	{Name: "Western series", Kind: core.KindSeries, Countries: []string{"US", "FR", "GB", "DE", "ES", "IT", "NL", "PT", "RU", "UK"}},
	{Name: "Japanese and Korean series", Kind: core.KindSeries, Countries: []string{"JP", "KP", "KR", "TH", "IN", "SG"}},
	{Name: "Other series", Kind: core.KindSeries},
}

func libraryRuleToProto(r *core.LibraryRule) *acquisitionv1.LibraryRule {
	return acquisitionv1.LibraryRule_builder{
		Id: new(r.ID.String()), Name: new(r.Name), Kind: new(itemKinds[r.Kind]), Enabled: new(r.Enabled),
		Languages: r.Languages, Countries: r.Countries, Genres: r.Genres,
		YearFrom: new(int32(r.YearFrom)), YearTo: new(int32(r.YearTo)),
		LibraryId: new(r.LibraryID.String()), QualityProfileId: optionalID(r.QualityProfileID),
	}.Build()
}

func libraryRulesToProto(rules []core.LibraryRule) []*acquisitionv1.LibraryRule {
	out := make([]*acquisitionv1.LibraryRule, len(rules))
	for i := range rules {
		out[i] = libraryRuleToProto(&rules[i])
	}
	return out
}

// ruleKind returns the movie or series kind of a rule's proto kind.
func ruleKind(k libraryv1.ItemKind) (core.ItemKind, error) {
	switch k {
	case libraryv1.ItemKind_ITEM_KIND_MOVIE:
		return core.KindMovie, nil
	case libraryv1.ItemKind_ITEM_KIND_SERIES:
		return core.KindSeries, nil
	}
	return "", invalid(fmt.Errorf("library rules are of movies or series, not of %v", k))
}

// cleanValues trims a condition's values and drops the empty ones.
func cleanValues(values []string) []string {
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" && v != "!" {
			out = append(out, v)
		}
	}
	return out
}

// fromProto returns the rule's fields a client sets, checking that its
// library holds titles of its kind; the ID, kind and position are the
// caller's.
func (s *LibraryRuleService) fromProto(ctx context.Context, p *acquisitionv1.LibraryRule, kind core.ItemKind) (core.LibraryRule, error) {
	r := core.LibraryRule{
		Name: strings.TrimSpace(p.GetName()), Kind: kind, Enabled: p.GetEnabled(),
		Languages: cleanValues(p.GetLanguages()), Countries: cleanValues(p.GetCountries()), Genres: cleanValues(p.GetGenres()),
		YearFrom: int(p.GetYearFrom()), YearTo: int(p.GetYearTo()),
	}
	var err error
	if r.LibraryID, err = core.ParseID(p.GetLibraryId()); err != nil {
		return core.LibraryRule{}, invalid(err)
	}
	if r.QualityProfileID, err = parseOptionalID(p.GetQualityProfileId()); err != nil {
		return core.LibraryRule{}, err
	}
	lib, err := s.store.Libraries().Get(ctx, r.LibraryID)
	if err != nil {
		return core.LibraryRule{}, connectError(ctx, err)
	}
	if want := map[core.ItemKind]core.LibraryKind{core.KindMovie: core.LibraryMovies, core.KindSeries: core.LibraryShows}[kind]; lib.Kind != want {
		return core.LibraryRule{}, invalid(fmt.Errorf("library %s is not a library of %s", lib.Name, kind))
	}
	if !r.QualityProfileID.IsZero() {
		if _, err := s.store.QualityProfiles().Get(ctx, r.QualityProfileID); err != nil {
			return core.LibraryRule{}, connectError(ctx, err)
		}
	}
	return r, nil
}

// ListLibraryRules lists the rules by kind and position, and the presets.
func (s *LibraryRuleService) ListLibraryRules(ctx context.Context, _ *acquisitionv1.ListLibraryRulesRequest) (*acquisitionv1.ListLibraryRulesResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	rules, err := s.store.LibraryRules().List(ctx)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	presets := make([]*acquisitionv1.LibraryRulePreset, len(libraryRulePresets))
	for i, p := range libraryRulePresets {
		presets[i] = acquisitionv1.LibraryRulePreset_builder{
			Name: new(p.Name), Kind: new(itemKinds[p.Kind]), Languages: p.Languages, Countries: p.Countries, Genres: p.Genres,
		}.Build()
	}
	return acquisitionv1.ListLibraryRulesResponse_builder{Rules: libraryRulesToProto(rules), Presets: presets}.Build(), nil
}

// ofKind returns the rules of a kind by position.
func ofKind(ctx context.Context, store core.Store, kind core.ItemKind) ([]core.LibraryRule, error) {
	all, err := store.LibraryRules().List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(r core.LibraryRule) bool { return r.Kind != kind }), nil
}

// CreateLibraryRule creates a rule last of its kind.
func (s *LibraryRuleService) CreateLibraryRule(ctx context.Context, req *acquisitionv1.CreateLibraryRuleRequest) (*acquisitionv1.CreateLibraryRuleResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	kind, err := ruleKind(req.GetRule().GetKind())
	if err != nil {
		return nil, err
	}
	r, err := s.fromProto(ctx, req.GetRule(), kind)
	if err != nil {
		return nil, err
	}
	r.ID = core.NewID()
	err = s.store.InTx(ctx, func(tx core.Store) error {
		rules, err := ofKind(ctx, tx, kind)
		if err != nil {
			return err
		}
		for _, o := range rules {
			r.Position = max(r.Position, o.Position+1)
		}
		return tx.LibraryRules().Put(ctx, &r)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.CreateLibraryRuleResponse_builder{Rule: libraryRuleToProto(&r)}.Build(), nil
}

// UpdateLibraryRule changes a rule but its kind and position.
func (s *LibraryRuleService) UpdateLibraryRule(ctx context.Context, req *acquisitionv1.UpdateLibraryRuleRequest) (*acquisitionv1.UpdateLibraryRuleResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetRule().GetId())
	if err != nil {
		return nil, invalid(err)
	}
	old, err := s.store.LibraryRules().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	r, err := s.fromProto(ctx, req.GetRule(), old.Kind)
	if err != nil {
		return nil, err
	}
	r.ID, r.Position = old.ID, old.Position
	if err := s.store.LibraryRules().Put(ctx, &r); err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.UpdateLibraryRuleResponse_builder{Rule: libraryRuleToProto(&r)}.Build(), nil
}

// DeleteLibraryRule deletes a rule.
func (s *LibraryRuleService) DeleteLibraryRule(ctx context.Context, req *acquisitionv1.DeleteLibraryRuleRequest) (*acquisitionv1.DeleteLibraryRuleResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetId())
	if err != nil {
		return nil, invalid(err)
	}
	if err := s.store.LibraryRules().Delete(ctx, id); err != nil {
		return nil, connectError(ctx, err)
	}
	return &acquisitionv1.DeleteLibraryRuleResponse{}, nil
}

// ReorderLibraryRules orders every rule of a kind.
func (s *LibraryRuleService) ReorderLibraryRules(ctx context.Context, req *acquisitionv1.ReorderLibraryRulesRequest) (*acquisitionv1.ReorderLibraryRulesResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	kind, err := ruleKind(req.GetKind())
	if err != nil {
		return nil, err
	}
	ids, err := parseIDs(ctx, req.GetIds())
	if err != nil {
		return nil, err
	}
	var out []core.LibraryRule
	err = s.store.InTx(ctx, func(tx core.Store) error {
		rules, err := ofKind(ctx, tx, kind)
		if err != nil {
			return err
		}
		if len(ids) != len(rules) {
			return fmt.Errorf("%w: the order names %d rules of the kind's %d", core.ErrInvalid, len(ids), len(rules))
		}
		byID := make(map[core.ID]core.LibraryRule, len(rules))
		for _, r := range rules {
			byID[r.ID] = r
		}
		for i, id := range ids {
			r, ok := byID[id]
			if !ok {
				return fmt.Errorf("%w: rule %s is not of the kind or named twice", core.ErrInvalid, id)
			}
			delete(byID, id)
			if r.Position != i {
				r.Position = i
				if err := tx.LibraryRules().Put(ctx, &r); err != nil {
					return err
				}
			}
			out = append(out, r)
		}
		return nil
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.ReorderLibraryRulesResponse_builder{Rules: libraryRulesToProto(out)}.Build(), nil
}

// MatchLibraryRule looks a title up and returns where it goes.
func (s *LibraryRuleService) MatchLibraryRule(ctx context.Context, req *acquisitionv1.MatchLibraryRuleRequest) (*acquisitionv1.MatchLibraryRuleResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	kind, err := ruleKind(req.GetKind())
	if err != nil {
		return nil, err
	}
	d, err := s.requests.Destination(ctx, kind, int(req.GetTmdbId()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.MatchLibraryRuleResponse_builder{
		RuleId: optionalID(d.RuleID), LibraryId: optionalID(d.LibraryID), QualityProfileId: optionalID(d.QualityProfileID),
	}.Build(), nil
}
