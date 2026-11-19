package store

import (
	"context"
	"fmt"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/metadatacandidate"
)

type candidates struct{ s *Store }

// MetadataCandidates returns the review queue.
func (s *Store) MetadataCandidates() core.MetadataCandidateRepository { return candidates{s} }

func (r candidates) Get(ctx context.Context, id core.ID) (core.MetadataCandidate, error) {
	row, err := r.s.read.MetadataCandidate.Get(ctx, id)
	if err != nil {
		return core.MetadataCandidate{}, mapErr(err, "get metadata candidate "+id.String())
	}
	return toCandidate(row), nil
}

func (r candidates) List(ctx context.Context, q core.CandidateQuery) (core.Page[core.MetadataCandidate], error) {
	if err := q.Validate(); err != nil {
		return core.Page[core.MetadataCandidate]{}, err
	}
	limit, err := pageSize(q.Limit, q.Offset)
	if err != nil {
		return core.Page[core.MetadataCandidate]{}, err
	}
	query := r.s.read.MetadataCandidate.Query()
	if !q.ItemID.IsZero() {
		query = query.Where(metadatacandidate.ItemID(q.ItemID))
	}
	if q.Status != "" {
		query = query.Where(metadatacandidate.Status(string(q.Status)))
	}
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return core.Page[core.MetadataCandidate]{}, mapErr(err, "count metadata candidates")
	}
	rows, err := query.Order(ent.Desc(metadatacandidate.FieldCreatedAt), ent.Desc(metadatacandidate.FieldID)).
		Limit(limit).Offset(q.Offset).All(ctx)
	if err != nil {
		return core.Page[core.MetadataCandidate]{}, mapErr(err, "list metadata candidates")
	}
	out := core.Page[core.MetadataCandidate]{Total: total, Items: make([]core.MetadataCandidate, len(rows))}
	for i, row := range rows {
		out.Items[i] = toCandidate(row)
	}
	return out, nil
}

func (r candidates) ReplacePending(ctx context.Context, itemID core.ID, list []core.MetadataCandidate) error {
	for i := range list {
		list[i].ItemID = itemID
		list[i].Status = core.CandidatePending
		if list[i].ID.IsZero() {
			list[i].ID = core.NewID()
		}
		if err := list[i].Validate(); err != nil {
			return err
		}
	}
	return r.s.writeTx(ctx, func(tx *Store) error {
		if _, err := tx.write.MetadataCandidate.Delete().Where(metadatacandidate.ItemID(itemID),
			metadatacandidate.Status(string(core.CandidatePending))).Exec(ctx); err != nil {
			return mapErr(err, "delete metadata candidates")
		}
		reviewed, err := tx.write.MetadataCandidate.Query().Where(metadatacandidate.ItemID(itemID),
			metadatacandidate.Status(string(core.CandidateRejected))).All(ctx)
		if err != nil {
			return mapErr(err, "list metadata candidates")
		}
		rejected := make(map[[2]string]bool, len(reviewed))
		for _, c := range reviewed {
			rejected[[2]string{c.Field, c.Value}] = true
		}
		var builders []*ent.MetadataCandidateCreate
		for _, c := range list {
			if rejected[[2]string{string(c.Field), c.Value}] {
				continue
			}
			builders = append(builders, tx.write.MetadataCandidate.Create().
				SetID(c.ID).SetItemID(itemID).SetField(string(c.Field)).SetValue(c.Value).
				SetSources(c.Sources).SetMatches(c.Matches).SetStatus(string(c.Status)).
				SetReason(c.Reason).SetCreatedAt(orNow(c.CreatedAt).UTC()))
		}
		return mapErr(tx.write.MetadataCandidate.CreateBulk(builders...).Exec(ctx), "insert metadata candidates")
	})
}

func (r candidates) SetStatus(ctx context.Context, id core.ID, status core.CandidateStatus) error {
	if !status.Valid() {
		return fmt.Errorf("%w: unknown candidate status %q", core.ErrInvalid, status)
	}
	err := r.s.write.MetadataCandidate.UpdateOneID(id).SetStatus(string(status)).Exec(ctx)
	return mapErr(err, "review metadata candidate "+id.String())
}

func toCandidate(c *ent.MetadataCandidate) core.MetadataCandidate {
	return core.MetadataCandidate{
		ID:        c.ID,
		ItemID:    c.ItemID,
		Field:     core.MetadataField(c.Field),
		Value:     c.Value,
		Sources:   c.Sources,
		Matches:   c.Matches,
		Status:    core.CandidateStatus(c.Status),
		Reason:    c.Reason,
		CreatedAt: c.CreatedAt.UTC(),
	}
}
