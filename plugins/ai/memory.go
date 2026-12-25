// What the model remembers about an owner: memories kept per owner, given to
// the model in its instructions while they fit a budget and found with recall
// beyond it, learned with the remember and forget tools and consolidated from
// each conversation that ends.

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/harness"
	"golang.org/x/text/unicode/norm"
)

// memoryEntry is a stored memory about an owner.
type memoryEntry struct {
	Text    string `json:"text"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
	// Used is when it was last given to the model; 0 means never.
	Used int64 `json:"used"`
	// Session is the session it was learned in; empty when the owner wrote it.
	Session string `json:"session"`
}

type memoryDocState struct {
	Memories map[string]memoryEntry `json:"memories"`
}

// memoryDoc is an owner's memories, by ID.
var memoryDoc = durable.DefineDocFamily(durable.DocFamilyDefinition[memoryDocState, string]{
	Kind:    "mavio.memories",
	Version: 1,
	Family:  true,
	CheckpointWhen: func(memoryDocState, []durable.Op, durable.CheckpointInfo) bool {
		return false
	},
	DocumentSemantics: durable.DocumentSemantics{Scope: durable.ScopeSession},
	Initial: func(string) memoryDocState {
		return memoryDocState{Memories: map[string]memoryEntry{}}
	},
})

// memoryBudget is how much of the instructions memories take, in characters (about 2,000 tokens).
const memoryBudget = 8000

// maxMemories is the most memories an owner has.
const maxMemories = 500

// tokenize splits text into words, and Han, kana and Hangul into pairs of characters.
func tokenize(text string) []string {
	normalized := strings.ToLower(norm.NFKC.String(text))
	var out []string
	var run []rune
	flush := func() {
		if len(run) == 0 {
			return
		}
		hasCJK := false
		for _, r := range run {
			if isCJK(r) {
				hasCJK = true
				break
			}
		}
		if hasCJK {
			if len(run) == 1 {
				out = append(out, string(run))
			} else {
				for i := 0; i+1 < len(run); i++ {
					out = append(out, string(run[i:i+2]))
				}
			}
		} else {
			out = append(out, string(run))
		}
		run = run[:0]
	}
	for _, r := range normalized {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			run = append(run, r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

type rankDoc struct {
	id   string
	text string
}

// rankMemories orders documents by their Okapi BM25 score for query, best
// first, leaving out those that do not match.
func rankMemories(query string, docs []rankDoc, limit int) []string {
	rawTerms := tokenize(query)
	if len(rawTerms) == 0 || len(docs) == 0 || limit <= 0 {
		return nil
	}
	seenTerm := make(map[string]bool, len(rawTerms))
	terms := make([]string, 0, len(rawTerms))
	for _, t := range rawTerms {
		if !seenTerm[t] {
			seenTerm[t] = true
			terms = append(terms, t)
		}
	}
	const (
		k1 = 1.2
		b  = 0.75
	)
	tokens := make([][]string, len(docs))
	totalLen := 0
	df := make(map[string]int)
	for i, d := range docs {
		toks := tokenize(d.text)
		tokens[i] = toks
		totalLen += len(toks)
		inDoc := make(map[string]bool, len(toks))
		for _, tok := range toks {
			if !inDoc[tok] {
				inDoc[tok] = true
				df[tok]++
			}
		}
	}
	avg := float64(totalLen) / float64(len(docs))
	if avg == 0 {
		avg = 1
	}

	type scoredDoc struct {
		id    string
		score float64
	}
	var scored []scoredDoc
	for i, d := range docs {
		toks := tokens[i]
		score := 0.0
		for _, term := range terms {
			freq := 0
			for _, tok := range toks {
				if tok == term {
					freq++
				}
			}
			if freq == 0 {
				continue
			}
			n := float64(df[term])
			idf := math.Log(1 + (float64(len(docs))-n+0.5)/(n+0.5))
			f := float64(freq)
			score += (idf * f * (k1 + 1)) / (f + k1*(1-b+(b*float64(len(toks)))/avg))
		}
		if score > 0 {
			scored = append(scored, scoredDoc{id: d.id, score: score})
		}
	}
	slices.SortStableFunc(scored, func(x, y scoredDoc) int {
		if x.score > y.score {
			return -1
		}
		if x.score < y.score {
			return 1
		}
		return 0
	})
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]string, len(scored))
	for i, s := range scored {
		out[i] = s.id
	}
	return out
}

// shownMemories returns the memories that fit the instructions, the most used
// first, and whether some did not fit.
func shownMemories(memories map[string]memoryEntry) ([]string, bool) {
	type item struct {
		id string
		m  memoryEntry
	}
	all := make([]item, 0, len(memories))
	for id, m := range memories {
		all = append(all, item{id: id, m: m})
	}
	slices.SortFunc(all, func(a, b item) int {
		if a.m.Used != b.m.Used {
			if a.m.Used > b.m.Used {
				return -1
			}
			return 1
		}
		if a.m.Updated != b.m.Updated {
			if a.m.Updated > b.m.Updated {
				return -1
			}
			return 1
		}
		return strings.Compare(a.id, b.id)
	})
	var ids []string
	size := 0
	for _, it := range all {
		size += len([]rune(it.m.Text)) + len(it.id) + 4
		if size > memoryBudget {
			return ids, true
		}
		ids = append(ids, it.id)
	}
	return ids, false
}

func formatMemoryLine(id string, m memoryEntry) string {
	return fmt.Sprintf("[%s] %s", id, m.Text)
}

func ownerOf(meta *sessionMeta) string {
	if meta != nil && meta.Memory && meta.Owner != "" {
		return meta.Owner
	}
	return ""
}

// memoryExtension builds the memory extension: the memories section and the
// remember, forget and recall tools.
func memoryExtension(now func() time.Time) *durable.Extension {
	if now == nil {
		now = time.Now
	}
	return &durable.Extension{
		Name: "mavio.memory",
		Sections: []*durable.PromptSection{
			harness.Section("memories", func(ctx context.Context, input durable.PromptInput) (*string, error) {
				meta, err := durable.Snapshot(ctx, input.Read, sessionMetaDoc, input.ConversationId)
				if err != nil {
					return nil, err
				}
				who := ownerOf(meta)
				if who == "" {
					return nil, nil
				}
				doc, err := durable.Snapshot(ctx, input.Read, memoryDoc, who)
				if err != nil {
					return nil, err
				}
				var memories map[string]memoryEntry
				if doc != nil {
					memories = doc.Memories
				}
				ids, more := shownMemories(memories)
				lines := make([]string, 0, len(ids)+2)
				lines = append(lines, "What you remember about the user, from earlier conversations. Use it without mentioning it unless asked; remember lasting facts and preferences the user tells you with remember, and forget what turns out wrong.")
				for _, id := range ids {
					lines = append(lines, formatMemoryLine(id, memories[id]))
				}
				if more {
					lines = append(lines, "More memories are not shown here: search them with recall.")
				}
				rendered := strings.Join(lines, "\n")
				return &rendered, nil
			}),
		},
		Tools: []*durable.ToolRegistration{
			harness.DefineTool(durable.ToolRegistration{
				ToolSchema: ai.ToolSchema{
					Name:        "remember",
					Description: "Remember something lasting the user told about themselves that the server does not hold, such as who they watch with or what they dislike. Not for what the server's settings or tools can set.",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"text": map[string]any{
								"type":        "string",
								"description": "The fact, as a short sentence about the user.",
							},
						},
						"required": []any{"text"},
					},
				},
				Replay: durable.ReplaySafe,
				Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
					meta, err := durable.Snapshot(ctx, api, sessionMetaDoc, api.ConversationId())
					if err != nil {
						return durable.ToolExecutionResult{}, err
					}
					who := ownerOf(meta)
					if who == "" {
						return durable.ToolExecutionResult{
							Output:  []ai.ToolResultMessageContent{ai.TextContent{Text: "Memory is off."}},
							IsError: new(true),
						}, nil
					}
					argMap, _ := args.(map[string]any)
					factText, _ := argMap["text"].(string)
					// The ID comes from the call, so that a replayed call adds the memory once.
					id := fmt.Sprintf("m%d.%d", api.ConversationId(), api.TaskId())
					t := now().UnixMilli()
					_, err = api.Commit(ctx, func(tx durable.Tx) (any, error) {
						draft, err := durable.TxDoc(tx, memoryDoc, who, who)
						if err != nil {
							return nil, err
						}
						cur, err := durable.DecodeDoc[memoryDocState](draft.Snapshot())
						if err != nil {
							return nil, err
						}
						if _, exists := cur.Memories[id]; exists {
							return nil, nil
						}
						for _, m := range cur.Memories {
							if m.Text == factText {
								return nil, nil
							}
						}
						mems := draft.Object("memories")
						if len(cur.Memories) >= maxMemories {
							oldestID := ""
							var oldest memoryEntry
							first := true
							for k, m := range cur.Memories {
								if first || m.Used < oldest.Used || (m.Used == oldest.Used && m.Updated < oldest.Updated) {
									oldestID, oldest, first = k, m, false
								}
							}
							if oldestID != "" {
								mems.Delete(oldestID)
							}
						}
						jval, err := durable.ToJsonValue(memoryEntry{
							Text:    factText,
							Created: t,
							Updated: t,
							Used:    t,
							Session: strconv.FormatInt(int64(api.ConversationId()), 10),
						})
						if err != nil {
							return nil, err
						}
						return nil, mems.Set(id, jval)
					})
					if err != nil {
						return durable.ToolExecutionResult{}, err
					}
					return durable.ToolExecutionResult{
						Output: []ai.ToolResultMessageContent{ai.TextContent{Text: fmt.Sprintf("Remembered as %s.", id)}},
					}, nil
				},
			}),
			harness.DefineTool(durable.ToolRegistration{
				ToolSchema: ai.ToolSchema{
					Name:        "forget",
					Description: "Forget memories that are wrong or that the user asks you to forget, by their IDs in brackets.",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"ids": map[string]any{
								"type":  "array",
								"items": map[string]any{"type": "string"},
							},
						},
						"required": []any{"ids"},
					},
				},
				Replay: durable.ReplaySafe,
				Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
					meta, err := durable.Snapshot(ctx, api, sessionMetaDoc, api.ConversationId())
					if err != nil {
						return durable.ToolExecutionResult{}, err
					}
					who := ownerOf(meta)
					if who == "" {
						return durable.ToolExecutionResult{
							Output:  []ai.ToolResultMessageContent{ai.TextContent{Text: "Memory is off."}},
							IsError: new(true),
						}, nil
					}
					argMap, _ := args.(map[string]any)
					rawIDs, _ := argMap["ids"].([]any)
					_, err = api.Commit(ctx, func(tx durable.Tx) (any, error) {
						draft, err := durable.TxDoc(tx, memoryDoc, who, who)
						if err != nil {
							return nil, err
						}
						mems := draft.Object("memories")
						for _, raw := range rawIDs {
							if s, ok := raw.(string); ok {
								mems.Delete(s)
							}
						}
						return nil, nil
					})
					if err != nil {
						return durable.ToolExecutionResult{}, err
					}
					return durable.ToolExecutionResult{
						Output: []ai.ToolResultMessageContent{ai.TextContent{Text: "Forgotten."}},
					}, nil
				},
			}),
			harness.DefineTool(durable.ToolRegistration{
				ToolSchema: ai.ToolSchema{
					Name:        "recall",
					Description: "Search what you remember about the user beyond the memories shown in your instructions.",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"query": map[string]any{"type": "string"},
							"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50},
						},
						"required": []any{"query"},
					},
				},
				Replay: durable.ReplaySafe,
				Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
					meta, err := durable.Snapshot(ctx, api, sessionMetaDoc, api.ConversationId())
					if err != nil {
						return durable.ToolExecutionResult{}, err
					}
					who := ownerOf(meta)
					if who == "" {
						return durable.ToolExecutionResult{
							Output:  []ai.ToolResultMessageContent{ai.TextContent{Text: "Memory is off."}},
							IsError: new(true),
						}, nil
					}
					argMap, _ := args.(map[string]any)
					query, _ := argMap["query"].(string)
					limit := 10
					if v, ok := asInt64(argMap["limit"]); ok && v > 0 {
						limit = int(v)
					}
					doc, err := durable.Snapshot(ctx, api, memoryDoc, who)
					if err != nil {
						return durable.ToolExecutionResult{}, err
					}
					var memories map[string]memoryEntry
					if doc != nil {
						memories = doc.Memories
					}
					docs := make([]rankDoc, 0, len(memories))
					for id, m := range memories {
						docs = append(docs, rankDoc{id: id, text: m.Text})
					}
					ids := rankMemories(query, docs, limit)
					t := now().UnixMilli()
					if len(ids) > 0 {
						_, err = api.Commit(ctx, func(tx durable.Tx) (any, error) {
							draft, err := durable.TxDoc(tx, memoryDoc, who, who)
							if err != nil {
								return nil, err
							}
							mems := draft.Object("memories")
							for _, id := range ids {
								if obj := mems.Object(id); obj != nil {
									if err := obj.Set("used", float64(t)); err != nil {
										return nil, err
									}
								}
							}
							return nil, nil
						})
						if err != nil {
							return durable.ToolExecutionResult{}, err
						}
					}
					txt := "Nothing remembered matches."
					if len(ids) > 0 {
						lines := make([]string, len(ids))
						for i, id := range ids {
							lines[i] = formatMemoryLine(id, memories[id])
						}
						txt = strings.Join(lines, "\n")
					}
					return durable.ToolExecutionResult{
						Output: []ai.ToolResultMessageContent{ai.TextContent{Text: txt}},
					}, nil
				},
			}),
		},
	}
}

// markMemoriesUsed records that the memories shown to a new conversation were used.
func markMemoriesUsed(ctx context.Context, h harness.Harness, owner string, nowMs int64) error {
	_, err := h.Commit(ctx, func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, memoryDoc, owner, owner)
		if err != nil {
			return nil, err
		}
		cur, err := durable.DecodeDoc[memoryDocState](draft.Snapshot())
		if err != nil {
			return nil, err
		}
		ids, _ := shownMemories(cur.Memories)
		mems := draft.Object("memories")
		for _, id := range ids {
			if obj := mems.Object(id); obj != nil {
				if err := obj.Set("used", float64(nowMs)); err != nil {
					return nil, err
				}
			}
		}
		return nil, nil
	})
	return err
}

type memoryChanges struct {
	Add    []string `json:"add"`
	Update []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"update"`
	Remove []string `json:"remove"`
}

const consolidationPrompt = `You maintain what an assistant of a media server remembers about its user between conversations.
Given the memories and a conversation that ended, propose changes: add lasting facts and preferences the user told about themselves that are not remembered yet; update memories the conversation corrects or makes more precise, and merge duplicates by updating one and removing the others; remove memories the conversation contradicts.
Remember only what the user said about themselves, never what the server holds (history, ratings, favorites, settings) or passing requests.
Answer with JSON only: {"add": ["..."], "update": [{"id": "...", "text": "..."}], "remove": ["..."]}. Answer {} when nothing changes.`

type consolidateOptions struct {
	owner      string
	session    string
	provider   string
	model      string
	transcript string
}

// consolidateMemories updates an owner's memories from a conversation's
// transcript with the conversation's model.
func consolidateMemories(ctx context.Context, h harness.Harness, models *ai.Models, o consolidateOptions, now func() time.Time) error {
	m := models.GetModel(o.provider, o.model)
	if m == nil {
		return fmt.Errorf("no model %s/%s", o.provider, o.model)
	}
	doc, err := durable.Snapshot(ctx, h, memoryDoc, o.owner)
	if err != nil {
		return err
	}
	var lines []string
	if doc != nil {
		for id, mem := range doc.Memories {
			lines = append(lines, formatMemoryLine(id, mem))
		}
		slices.Sort(lines)
	}
	listed := strings.Join(lines, "\n")
	if listed == "" {
		listed = "(none)"
	}
	answer := models.CompleteSimple(ctx, m, ai.Context{
		SystemPrompt: consolidationPrompt,
		Messages: []ai.Message{
			ai.UserMessage{
				Content:   ai.UserText(fmt.Sprintf("Memories:\n%s\n\nConversation:\n%s", listed, o.transcript)),
				Timestamp: now().UnixMilli(),
			},
		},
	})
	if answer == nil {
		return nil
	}
	txt := assistantText(answer)
	start := strings.IndexByte(txt, '{')
	end := strings.LastIndexByte(txt, '}')
	if start < 0 || end < start {
		return nil
	}
	var changes memoryChanges
	if err := json.Unmarshal([]byte(txt[start:end+1]), &changes); err != nil {
		return err
	}
	t := now().UnixMilli()
	_, err = h.Commit(ctx, func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, memoryDoc, o.owner, o.owner)
		if err != nil {
			return nil, err
		}
		cur, err := durable.DecodeDoc[memoryDocState](draft.Snapshot())
		if err != nil {
			return nil, err
		}
		mems := draft.Object("memories")
		for _, id := range changes.Remove {
			mems.Delete(id)
			delete(cur.Memories, id)
		}
		for _, u := range changes.Update {
			trimmed := strings.TrimSpace(u.Text)
			if trimmed == "" {
				continue
			}
			if _, ok := cur.Memories[u.ID]; !ok {
				continue
			}
			trimmed = truncateRunes(trimmed, 1000)
			if obj := mems.Object(u.ID); obj != nil {
				if err := obj.Set("text", trimmed); err != nil {
					return nil, err
				}
				if err := obj.Set("updated", float64(t)); err != nil {
					return nil, err
				}
				m := cur.Memories[u.ID]
				m.Text = trimmed
				m.Updated = t
				cur.Memories[u.ID] = m
			}
		}
		for _, a := range changes.Add {
			trimmed := strings.TrimSpace(a)
			if trimmed == "" || len(cur.Memories) >= maxMemories {
				continue
			}
			dup := false
			for _, m := range cur.Memories {
				if m.Text == trimmed {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			trimmed = truncateRunes(trimmed, 1000)
			id := "c" + newUUID()[:8]
			entry := memoryEntry{
				Text:    trimmed,
				Created: t,
				Updated: t,
				Used:    0,
				Session: o.session,
			}
			jval, err := durable.ToJsonValue(entry)
			if err != nil {
				return nil, err
			}
			if err := mems.Set(id, jval); err != nil {
				return nil, err
			}
			cur.Memories[id] = entry
		}
		return nil, nil
	})
	return err
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
