package rpc

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"golang.org/x/text/language"

	"github.com/mavioai/mavio/libs/core"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
)

var (
	genders = map[core.Gender]libraryv1.Gender{
		core.GenderUnknown: libraryv1.Gender_GENDER_UNSPECIFIED,
		core.GenderFemale:  libraryv1.Gender_GENDER_FEMALE,
		core.GenderMale:    libraryv1.Gender_GENDER_MALE,
	}
	gendersFromProto = reverse(genders)

	studioKinds = map[core.StudioKind]libraryv1.StudioKind{
		core.StudioGeneric: libraryv1.StudioKind_STUDIO_KIND_STUDIO,
		core.StudioNetwork: libraryv1.StudioKind_STUDIO_KIND_NETWORK,
		core.StudioMaker:   libraryv1.StudioKind_STUDIO_KIND_MAKER,
		core.StudioLabel:   libraryv1.StudioKind_STUDIO_KIND_LABEL,
	}
	studioKindsFromProto = reverse(studioKinds)

	candidateStatuses = map[core.CandidateStatus]libraryv1.CandidateStatus{
		core.CandidatePending:  libraryv1.CandidateStatus_CANDIDATE_STATUS_PENDING,
		core.CandidateAccepted: libraryv1.CandidateStatus_CANDIDATE_STATUS_ACCEPTED,
		core.CandidateRejected: libraryv1.CandidateStatus_CANDIDATE_STATUS_REJECTED,
	}
	candidateStatusesFromProto = reverse(candidateStatuses)
)

// ids parses IDs the request's validation has checked.
func ids(list []string) []core.ID {
	var out []core.ID
	for _, s := range list {
		out = append(out, core.MustParseID(s))
	}
	return out
}

func aliasesToProto(aliases []core.PersonAlias) []*libraryv1.PersonAlias {
	out := make([]*libraryv1.PersonAlias, len(aliases))
	for i, a := range aliases {
		out[i] = libraryv1.PersonAlias_builder{Name: &a.Name, Language: &a.Language}.Build()
	}
	return out
}

func stringMap(m map[core.Provider]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[string(k)] = v
	}
	return out
}

// StudioService implements mavio.library.v1.StudioService.
type StudioService struct{ store core.Store }

var _ libraryv1connect.StudioServiceHandler = (*StudioService)(nil)

// NewStudioService returns a StudioService backed by store.
func NewStudioService(store core.Store) *StudioService { return &StudioService{store: store} }

// studiosToProto converts studios with their images and the number of
// items the caller may access that each is credited on.
func (s *StudioService) studiosToProto(ctx context.Context, list []core.Studio) ([]*libraryv1.Studio, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	access := p.User.EffectiveAccess()
	libs, ok := libraryScope(&access, nil)
	owners := make([]core.ID, len(list))
	for i, st := range list {
		owners[i] = st.ID
	}
	images, err := s.store.Images().ListForOwners(ctx, owners)
	if err != nil {
		return nil, err
	}
	out := make([]*libraryv1.Studio, len(list))
	for i := range list {
		st := &list[i]
		count := 0
		if ok {
			page, err := s.store.Items().Query(ctx, core.ItemQuery{
				LibraryIDs: libs, StudioIDs: []core.ID{st.ID}, Limits: access.ContentLimits, Limit: 1,
			})
			if err != nil {
				return nil, err
			}
			count = page.Total
		}
		out[i] = libraryv1.Studio_builder{
			Id: new(st.ID.String()), Kind: new(studioKinds[st.Kind]), Name: &st.Name, OriginalName: &st.OriginalName,
			Aliases: st.Aliases, ExternalIds: stringMap(st.ExternalIDs), Images: imagesToProto(ctx, images[st.ID]),
			CreateTime: timestamp(st.CreatedAt), ItemCount: new(int32(count)),
		}.Build()
	}
	return out, nil
}

func (s *StudioService) studio(ctx context.Context, id core.ID) (*libraryv1.Studio, error) {
	st, err := s.store.Studios().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := s.studiosToProto(ctx, []core.Studio{st})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return out[0], nil
}

// ListStudios lists studios by name.
func (s *StudioService) ListStudios(ctx context.Context, req *libraryv1.ListStudiosRequest) (*libraryv1.ListStudiosResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	q := core.StudioQuery{Search: req.GetSearch(), Limit: int(req.GetLimit()), Offset: int(req.GetOffset())}
	for _, k := range req.GetKinds() {
		q.Kinds = append(q.Kinds, studioKindsFromProto[k])
	}
	page, err := s.store.Studios().List(ctx, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := s.studiosToProto(ctx, page.Items)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.ListStudiosResponse_builder{Studios: out, Total: new(int32(page.Total))}.Build(), nil
}

// GetStudio returns a studio.
func (s *StudioService) GetStudio(ctx context.Context, req *libraryv1.GetStudioRequest) (*libraryv1.GetStudioResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	out, err := s.studio(ctx, core.MustParseID(req.GetId()))
	if err != nil {
		return nil, err
	}
	return libraryv1.GetStudioResponse_builder{Studio: out}.Build(), nil
}

// UpdateStudio changes a studio's names, kind and external IDs.
func (s *StudioService) UpdateStudio(ctx context.Context, req *libraryv1.UpdateStudioRequest) (*libraryv1.UpdateStudioResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	in := req.GetStudio()
	id, err := core.ParseID(in.GetId())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	st, err := s.store.Studios().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	st.Kind, st.Name, st.OriginalName = studioKindsFromProto[in.GetKind()], in.GetName(), in.GetOriginalName()
	st.Aliases, st.ExternalIDs = in.GetAliases(), providerIDs(in.GetExternalIds())
	if err := s.store.Studios().Update(ctx, &st); err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := s.studio(ctx, id)
	if err != nil {
		return nil, err
	}
	return libraryv1.UpdateStudioResponse_builder{Studio: out}.Build(), nil
}

// MergeStudios merges a studio into another, which takes its names,
// external IDs, items and import lists.
func (s *StudioService) MergeStudios(ctx context.Context, req *libraryv1.MergeStudiosRequest) (*libraryv1.MergeStudiosResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	target := core.MustParseID(req.GetTargetId())
	if err := s.store.Studios().Merge(ctx, core.MustParseID(req.GetSourceId()), target); err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := s.studio(ctx, target)
	if err != nil {
		return nil, err
	}
	return libraryv1.MergeStudiosResponse_builder{Studio: out}.Build(), nil
}

// DeleteStudio deletes a studio; its items keep their studio names.
func (s *StudioService) DeleteStudio(ctx context.Context, req *libraryv1.DeleteStudioRequest) (*libraryv1.DeleteStudioResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	if err := s.store.Studios().Delete(ctx, core.MustParseID(req.GetId())); err != nil {
		return nil, connectError(ctx, err)
	}
	return &libraryv1.DeleteStudioResponse{}, nil
}

// GenreService implements mavio.library.v1.GenreService.
type GenreService struct{ store core.Store }

var _ libraryv1connect.GenreServiceHandler = (*GenreService)(nil)

// NewGenreService returns a GenreService backed by store.
func NewGenreService(store core.Store) *GenreService { return &GenreService{store: store} }

// genreLanguage returns the language to name genres in for the caller,
// with its script, as genres name Chinese ("zh-Hans").
func genreLanguage(ctx context.Context) string { return genreLanguageOf(wantedLanguages(ctx)) }

func genreLanguageOf(tags []language.Tag) string {
	if len(tags) == 0 {
		return ""
	}
	base, _ := tags[0].Base()
	script, _ := tags[0].Script()
	return base.String() + "-" + script.String()
}

func genreToProto(g *core.Genre, lang string) *libraryv1.Genre {
	return libraryv1.Genre_builder{Key: &g.Key, Names: g.Names, Aliases: g.Aliases, Name: new(g.NameIn(lang))}.Build()
}

// ListGenres lists the genres whose keys start with a prefix.
func (s *GenreService) ListGenres(ctx context.Context, req *libraryv1.ListGenresRequest) (*libraryv1.ListGenresResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	list, err := s.store.Genres().List(ctx, req.GetPrefix())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	lang := genreLanguage(ctx)
	out := make([]*libraryv1.Genre, len(list))
	for i := range list {
		out[i] = genreToProto(&list[i], lang)
	}
	return libraryv1.ListGenresResponse_builder{Genres: out}.Build(), nil
}

// UpdateGenre replaces a genre's names and aliases, creating it when it
// is new.
func (s *GenreService) UpdateGenre(ctx context.Context, req *libraryv1.UpdateGenreRequest) (*libraryv1.UpdateGenreResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	in := req.GetGenre()
	g := core.Genre{Key: in.GetKey(), Names: in.GetNames(), Aliases: in.GetAliases()}
	if err := s.store.Genres().Replace(ctx, &g); err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.UpdateGenreResponse_builder{Genre: genreToProto(&g, genreLanguage(ctx))}.Build(), nil
}

// PersonService implements mavio.library.v1.PersonService.
type PersonService struct{ store core.Store }

var _ libraryv1connect.PersonServiceHandler = (*PersonService)(nil)

// NewPersonService returns a PersonService backed by store.
func NewPersonService(store core.Store) *PersonService { return &PersonService{store: store} }

func (s *PersonService) person(ctx context.Context, id core.ID) (*libraryv1.Person, error) {
	p, err := s.store.People().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	images, err := s.store.Images().ListForOwner(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return personToProto(ctx, &p, images), nil
}

// UpdatePerson changes a person's name, overview, gender, aliases and
// external IDs.
func (s *PersonService) UpdatePerson(ctx context.Context, req *libraryv1.UpdatePersonRequest) (*libraryv1.UpdatePersonResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	id := core.MustParseID(req.GetId())
	p, err := s.store.People().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	p.Name, p.Overview, p.Gender = req.GetName(), req.GetOverview(), gendersFromProto[req.GetGender()]
	p.Aliases = nil
	for _, a := range req.GetAliases() {
		p.AddAlias(core.PersonAlias{Name: a.GetName(), Language: a.GetLanguage()})
	}
	p.ExternalIDs = providerIDs(req.GetExternalIds())
	if err := s.store.People().Upsert(ctx, p); err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := s.person(ctx, id)
	if err != nil {
		return nil, err
	}
	return libraryv1.UpdatePersonResponse_builder{Person: out}.Build(), nil
}

// MergePeople merges a person into another, who takes their names,
// external IDs and credits.
func (s *PersonService) MergePeople(ctx context.Context, req *libraryv1.MergePeopleRequest) (*libraryv1.MergePeopleResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	target := core.MustParseID(req.GetTargetId())
	if err := s.store.People().Merge(ctx, core.MustParseID(req.GetSourceId()), target); err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := s.person(ctx, target)
	if err != nil {
		return nil, err
	}
	return libraryv1.MergePeopleResponse_builder{Person: out}.Build(), nil
}

// MetadataReviewService implements mavio.library.v1.MetadataReviewService.
type MetadataReviewService struct{ store core.Store }

var _ libraryv1connect.MetadataReviewServiceHandler = (*MetadataReviewService)(nil)

// NewMetadataReviewService returns a MetadataReviewService backed by store.
func NewMetadataReviewService(store core.Store) *MetadataReviewService {
	return &MetadataReviewService{store: store}
}

func candidateToProto(c *core.MetadataCandidate, itemName string) *libraryv1.MetadataCandidate {
	return libraryv1.MetadataCandidate_builder{
		Id: new(c.ID.String()), ItemId: new(c.ItemID.String()), ItemName: &itemName, Field: new(metadataFields[c.Field]),
		Value: &c.Value, Sources: c.Sources, Matches: idStrings(c.Matches), Status: new(candidateStatuses[c.Status]),
		Reason: &c.Reason, CreateTime: timestamp(c.CreatedAt),
	}.Build()
}

// ListCandidates lists the values metadata left for review, of an item or
// of all.
func (s *MetadataReviewService) ListCandidates(ctx context.Context, req *libraryv1.ListCandidatesRequest) (*libraryv1.ListCandidatesResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	q := core.CandidateQuery{
		Status: candidateStatusesFromProto[req.GetStatus()], Limit: int(req.GetLimit()), Offset: int(req.GetOffset()),
	}
	if req.GetItemId() != "" {
		q.ItemID = core.MustParseID(req.GetItemId())
	}
	page, err := s.store.MetadataCandidates().List(ctx, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	var itemIDs []core.ID
	for _, c := range page.Items {
		if !slices.Contains(itemIDs, c.ItemID) {
			itemIDs = append(itemIDs, c.ItemID)
		}
	}
	names := map[core.ID]string{}
	for _, id := range itemIDs {
		it, err := s.store.Items().Get(ctx, id)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		names[id] = it.Name
	}
	out := make([]*libraryv1.MetadataCandidate, len(page.Items))
	for i := range page.Items {
		out[i] = candidateToProto(&page.Items[i], names[page.Items[i].ItemID])
	}
	return libraryv1.ListCandidatesResponse_builder{Candidates: out, Total: new(int32(page.Total))}.Build(), nil
}

// ReviewCandidate accepts or rejects a value left for review. Accepting
// writes it into the item, for a person or studio as the match chosen,
// and locks the field so refreshes keep it.
func (s *MetadataReviewService) ReviewCandidate(ctx context.Context, req *libraryv1.ReviewCandidateRequest) (*libraryv1.ReviewCandidateResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	id := core.MustParseID(req.GetId())
	var c core.MetadataCandidate
	var it core.Item
	err := s.store.InTx(ctx, func(tx core.Store) error {
		var err error
		if c, err = tx.MetadataCandidates().Get(ctx, id); err != nil {
			return err
		}
		if it, err = tx.Items().Get(ctx, c.ItemID); err != nil {
			return err
		}
		c.Status = core.CandidateRejected
		if req.GetAccept() {
			var match core.ID
			if req.GetMatchId() != "" {
				match = core.MustParseID(req.GetMatchId())
			}
			if err := accept(ctx, tx, &it, &c, match); err != nil {
				return err
			}
			c.Status = core.CandidateAccepted
		}
		return tx.MetadataCandidates().SetStatus(ctx, c.ID, c.Status)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.ReviewCandidateResponse_builder{Candidate: candidateToProto(&c, it.Name)}.Build(), nil
}

// accept writes a candidate's value into its item and locks its field.
func accept(ctx context.Context, tx core.Store, it *core.Item, c *core.MetadataCandidate, match core.ID) error {
	if (c.Field == core.FieldCast || c.Field == core.FieldStudios) && len(c.Matches) > 0 && !slices.Contains(c.Matches, match) {
		return fmt.Errorf("%w: choose one of the candidate's matches", core.ErrInvalid)
	}
	add := func(list *[]string) {
		if !slices.ContainsFunc(*list, func(v string) bool { return strings.EqualFold(v, c.Value) }) {
			*list = append(*list, c.Value)
		}
	}
	switch c.Field {
	case core.FieldName:
		it.Name = c.Value
	case core.FieldOverview:
		it.Overview = c.Value
	case core.FieldOfficialRating:
		it.OfficialRating = c.Value
	case core.FieldGenres:
		add(&it.Genres)
	case core.FieldTags:
		add(&it.Tags)
	case core.FieldStudios:
		add(&it.Studios)
		if !match.IsZero() {
			i := slices.IndexFunc(it.Studios, func(v string) bool { return strings.EqualFold(v, c.Value) })
			ids := make([]core.ID, 0, len(it.StudioIDs)+1)
			for _, sid := range it.StudioIDs {
				if !slices.Contains(c.Matches, sid) {
					ids = append(ids, sid)
				}
			}
			it.StudioIDs = slices.Insert(ids, min(i, len(ids)), match)
		}
	case core.FieldCast:
		if match.IsZero() {
			return fmt.Errorf("%w: a cast candidate is accepted as one of its matches", core.ErrInvalid)
		}
		credits, err := tx.People().CreditsForItem(ctx, it.ID)
		if err != nil {
			return err
		}
		for i, cr := range credits {
			if slices.Contains(c.Matches, cr.PersonID) {
				credits[i].PersonID = match
			}
		}
		if err := tx.People().ReplaceCredits(ctx, it.ID, credits); err != nil {
			return err
		}
	default:
		return connect.NewError(connect.CodeUnimplemented, fmt.Errorf("candidates for %s cannot be accepted", c.Field))
	}
	if !slices.Contains(it.LockedFields, c.Field) {
		it.LockedFields = append(it.LockedFields, c.Field)
	}
	return tx.Items().Upsert(ctx, *it)
}
