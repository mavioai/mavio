package subtitles

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const (
	// glossaryCast is how many of the cast the glossary names.
	glossaryCast = 12
	// batchContextLines is how many cues before a batch go with it as
	// context, with their translations, at least.
	batchContextLines = 6
)

// glossarySchema is the answer an AI model gives when asked for the
// glossary.
const glossarySchema = `{"type":"object","properties":{"terms":{"type":"array","items":{"type":"object",` +
	`"properties":{"source":{"type":"string"},"target":{"type":"string"}},"required":["source","target"],` +
	`"additionalProperties":false}}},"required":["terms"],"additionalProperties":false}`

// glossaryTerm is a name and how it is translated; AI models answer its
// fields in lower case.
type glossaryTerm = core.SubtitleGlossaryTerm

// glossary asks the first AI model of a translation once how to
// translate the target's title and the names of its cast and characters,
// so that every batch translates them alike: those known, from the
// series' other episodes, as they were, and only the others asked about;
// none when there are none, or it cannot tell.
func (r *Runtime) glossary(ctx context.Context, t *target, tr *translation, known []glossaryTerm) []glossaryTerm {
	var c *chained
	for i := range tr.candidates {
		if tr.candidates[i].isAI() {
			c = &tr.candidates[i]
			break
		}
	}
	if c == nil {
		return known
	}
	var names []string
	for _, name := range r.castNames(ctx, t, glossaryCast, true) {
		if !slices.ContainsFunc(known, func(term glossaryTerm) bool { return term.Source == name }) {
			names = append(names, name)
		}
	}
	// The title alone is not worth asking about.
	if len(names) == 0 || len(names) == 1 && len(known) == 0 {
		return known
	}
	values := tr.values(*c)
	req := pluginv1.CompleteAiRequest_builder{
		System: proto.String(fmt.Sprintf("You prepare the translation of a subtitle from %s to %s. "+
			"Give how each of the names and the title the user lists is written in %s subtitles: "+
			"the usual rendering of a person's name in %s, or the name as it is when it is not translated.",
			values["sourceLanguage"], values["targetLanguage"], values["targetLanguage"], values["targetLanguage"])),
		Messages:     []*pluginv1.AiMessage{userMessage(strings.Join(names, "\n"))},
		OutputSchema: proto.String(glossarySchema),
	}.Build()
	resp, err := r.complete(ctx, tr.s, tr.record, c.translator, req)
	if err != nil {
		tr.logger.WarnContext(ctx, "subtitle glossary", "translator", c.name, "err", err)
		return known
	}
	var answer struct {
		Terms []glossaryTerm `json:"terms"`
	}
	if err := json.Unmarshal([]byte(cmp.Or(resp.GetOutputJson(), strings.TrimSpace(resp.GetText()))), &answer); err != nil {
		tr.logger.WarnContext(ctx, "subtitle glossary", "translator", c.name, "err", err)
		return known
	}
	terms := slices.Clone(known)
	for _, term := range answer.Terms {
		src, tgt := strings.TrimSpace(term.Source), strings.TrimSpace(term.Target)
		if src != "" && tgt != "" {
			terms = append(terms, glossaryTerm{Source: src, Target: tgt})
		}
	}
	return terms
}

// glossaryText is how AI models are told to write the glossary's names:
// as a reference for the lines that say them, never as text of its own.
func glossaryText(terms []glossaryTerm) string {
	if len(terms) == 0 {
		return ""
	}
	lines := make([]string, len(terms))
	for i, term := range terms {
		lines[i] = term.Source + " → " + term.Target
	}
	return "The names and title these subtitles may mention, and how to write them, for reference only: " +
		"write a name so where a line says it, the same in every line, but never add a name a line does not say, " +
		"and never give this list itself as a translation:\n" + strings.Join(lines, "\n")
}

// batchContext returns the cues before an item given to AI models as the
// context of a batch, with their translations: those the settings give,
// and at least batchContextLines.
func (tr *translation) batchContext(it *cueItem) string {
	i := slices.Index(tr.items, it)
	if i <= 0 {
		return ""
	}
	from := max(0, i-max(tr.s.ContextBefore, batchContextLines))
	var lines []string
	for _, c := range tr.items[from:i] {
		cl := contextLine{Position: c.position, Line: strings.Join(c.lines, " ")}
		if c.translated != nil && !c.kept {
			cl.Translation = strings.TrimSpace(strings.Join(c.translated, " "))
		}
		lines = append(lines, marshalJSON(cl))
	}
	return strings.Join(lines, "\n")
}
