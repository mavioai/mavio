package rpc

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/mavioai/mavio/apps/server/internal/acquisition"
	"github.com/mavioai/mavio/apps/server/internal/releases"
	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/core"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/release"
)

// TitleRuleService implements mavio.acquisition.v1.TitleRuleService.
type TitleRuleService struct {
	store core.Store
}

var _ acquisitionv1connect.TitleRuleServiceHandler = (*TitleRuleService)(nil)

// NewTitleRuleService returns a TitleRuleService backed by store.
func NewTitleRuleService(store core.Store) *TitleRuleService { return &TitleRuleService{store: store} }

var titleRuleKinds = map[core.TitleRuleKind]acquisitionv1.TitleRuleKind{
	core.TitleRuleBlock:         acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_BLOCK,
	core.TitleRuleReplace:       acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_REPLACE,
	core.TitleRuleOffset:        acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_OFFSET,
	core.TitleRuleReplaceOffset: acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_REPLACE_OFFSET,
}

func titleRuleToProto(r *core.TitleRule) *acquisitionv1.TitleRule {
	return acquisitionv1.TitleRule_builder{
		Id: new(r.ID.String()), Line: new(r.Line), Kind: new(titleRuleKinds[r.Kind]), Enabled: new(r.Enabled),
		ItemId: optionalID(r.ItemID), Comment: new(r.Comment),
	}.Build()
}

func titleRulesToProto(rules []core.TitleRule) []*acquisitionv1.TitleRule {
	out := make([]*acquisitionv1.TitleRule, len(rules))
	for i := range rules {
		out[i] = titleRuleToProto(&rules[i])
	}
	return out
}

// scope returns the rules of a scope: an item's, or the global ones.
func (s *TitleRuleService) scope(ctx context.Context, store core.Store, item core.ID) ([]core.TitleRule, error) {
	if !item.IsZero() {
		return store.TitleRules().ListForItem(ctx, item)
	}
	all, err := store.TitleRules().List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(r core.TitleRule) bool { return !r.ItemID.IsZero() }), nil
}

// ListTitleRules lists the rules of a scope in the order they apply.
func (s *TitleRuleService) ListTitleRules(ctx context.Context, req *acquisitionv1.ListTitleRulesRequest) (*acquisitionv1.ListTitleRulesResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	item, err := parseOptionalID(req.GetItemId())
	if err != nil {
		return nil, err
	}
	rules, err := s.scope(ctx, s.store, item)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.ListTitleRulesResponse_builder{Rules: titleRulesToProto(rules)}.Build(), nil
}

// ruleLine returns a rule's line and its kind; a line that does not parse
// or is a comment is invalid.
func ruleLine(line string) (string, core.TitleRuleKind, error) {
	line = strings.TrimSpace(line)
	kind, err := acquire.TitleRuleKind(line)
	if err != nil {
		return "", "", invalid(err)
	}
	return line, kind, nil
}

// CreateTitleRule creates a rule last in its scope.
func (s *TitleRuleService) CreateTitleRule(ctx context.Context, req *acquisitionv1.CreateTitleRuleRequest) (*acquisitionv1.CreateTitleRuleResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	p := req.GetRule()
	line, kind, err := ruleLine(p.GetLine())
	if err != nil {
		return nil, err
	}
	item, err := parseOptionalID(p.GetItemId())
	if err != nil {
		return nil, err
	}
	if !item.IsZero() {
		it, err := s.store.Items().Get(ctx, item)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		if it.Kind != core.KindMovie && it.Kind != core.KindSeries {
			return nil, invalid(fmt.Errorf("title rules belong to movies and series, not to %s %s", it.Kind, it.ID))
		}
	}
	r := core.TitleRule{ID: core.NewID(), Line: line, Kind: kind, Enabled: p.GetEnabled(), ItemID: item, Comment: strings.TrimSpace(p.GetComment())}
	err = s.store.InTx(ctx, func(tx core.Store) error {
		rules, err := s.scope(ctx, tx, item)
		if err != nil {
			return err
		}
		for _, o := range rules {
			r.Position = max(r.Position, o.Position+1)
		}
		return tx.TitleRules().Put(ctx, &r)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.CreateTitleRuleResponse_builder{Rule: titleRuleToProto(&r)}.Build(), nil
}

// UpdateTitleRule changes a rule's line, whether it is enabled and its
// comment; its scope and position stay.
func (s *TitleRuleService) UpdateTitleRule(ctx context.Context, req *acquisitionv1.UpdateTitleRuleRequest) (*acquisitionv1.UpdateTitleRuleResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	p := req.GetRule()
	id, err := core.ParseID(p.GetId())
	if err != nil {
		return nil, invalid(err)
	}
	line, kind, err := ruleLine(p.GetLine())
	if err != nil {
		return nil, err
	}
	var r core.TitleRule
	err = s.store.InTx(ctx, func(tx core.Store) error {
		if r, err = tx.TitleRules().Get(ctx, id); err != nil {
			return err
		}
		r.Line, r.Kind, r.Enabled, r.Comment = line, kind, p.GetEnabled(), strings.TrimSpace(p.GetComment())
		return tx.TitleRules().Put(ctx, &r)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.UpdateTitleRuleResponse_builder{Rule: titleRuleToProto(&r)}.Build(), nil
}

// DeleteTitleRule deletes a rule.
func (s *TitleRuleService) DeleteTitleRule(ctx context.Context, req *acquisitionv1.DeleteTitleRuleRequest) (*acquisitionv1.DeleteTitleRuleResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetId())
	if err != nil {
		return nil, invalid(err)
	}
	if err := s.store.TitleRules().Delete(ctx, id); err != nil {
		return nil, connectError(ctx, err)
	}
	return &acquisitionv1.DeleteTitleRuleResponse{}, nil
}

// ReorderTitleRules orders every rule of a scope.
func (s *TitleRuleService) ReorderTitleRules(ctx context.Context, req *acquisitionv1.ReorderTitleRulesRequest) (*acquisitionv1.ReorderTitleRulesResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	item, err := parseOptionalID(req.GetItemId())
	if err != nil {
		return nil, err
	}
	ids, err := parseIDs(ctx, req.GetIds())
	if err != nil {
		return nil, err
	}
	var out []core.TitleRule
	err = s.store.InTx(ctx, func(tx core.Store) error {
		rules, err := s.scope(ctx, tx, item)
		if err != nil {
			return err
		}
		byID := make(map[core.ID]core.TitleRule, len(rules))
		for _, r := range rules {
			byID[r.ID] = r
		}
		if len(ids) != len(rules) {
			return fmt.Errorf("%w: the order names %d rules of the scope's %d", core.ErrInvalid, len(ids), len(rules))
		}
		for i, id := range ids {
			r, ok := byID[id]
			if !ok {
				return fmt.Errorf("%w: rule %s is not of the scope or named twice", core.ErrInvalid, id)
			}
			delete(byID, id)
			if r.Position != i {
				r.Position = i
				if err := tx.TitleRules().Put(ctx, &r); err != nil {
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
	return acquisitionv1.ReorderTitleRulesResponse_builder{Rules: titleRulesToProto(out)}.Build(), nil
}

// TestTitleRules applies the stored rules, or the lines given, to a name and
// parses it as searches parse releases.
func (s *TitleRuleService) TestTitleRules(ctx context.Context, req *acquisitionv1.TestTitleRulesRequest) (*acquisitionv1.TestTitleRulesResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	item, err := parseOptionalID(req.GetItemId())
	if err != nil {
		return nil, err
	}
	var kind release.Kind
	if !item.IsZero() {
		it, err := s.store.Items().Get(ctx, item)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		switch it.Kind {
		case core.KindMovie:
			kind = release.Movie
		case core.KindSeries:
			kind = release.Series
		}
	}
	var (
		rules *acquire.TitleRules
		bad   []*acquisitionv1.InvalidTitleRule
	)
	if lines := req.GetLines(); len(lines) > 0 {
		rules = &acquire.TitleRules{}
		for _, line := range lines {
			r, err := release.ParseTitleRule(line)
			switch {
			case err != nil:
				bad = append(bad, acquisitionv1.InvalidTitleRule_builder{Line: new(line), Message: new(err.Error())}.Build())
			case r.Kind != release.RuleComment:
				rules.Global = append(rules.Global, r)
			}
		}
		// The lines stand for the scope tested: the global rules, or the
		// item's alone.
		item = core.NilID
	} else if rules, err = acquisition.LoadTitleRules(ctx, s.store, slog.Default()); err != nil {
		return nil, connectError(ctx, err)
	}
	res := rules.Apply(item, req.GetTitle(), releases.Description(req.GetDescription()))
	ids, title := release.ExtractExplicitIDs(res.Title)
	parsed := releases.Parse(releases.Release{Release: pluginv1.Release_builder{Title: new(title), Description: new(res.Description)}.Build()}, kind, nil, core.NilID)
	parsed.TitleRules = res.Applied
	return acquisitionv1.TestTitleRulesResponse_builder{
		Title: new(title), Description: new(res.Description), Applied: res.Applied,
		Parsed: parsedToProto(parsed), ExplicitIds: ids.IDs, Invalid: bad,
	}.Build(), nil
}
