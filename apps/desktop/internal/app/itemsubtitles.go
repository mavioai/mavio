package app

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// subtitleFormats are the formats of a subtitle file uploaded.
var subtitleFormats = []string{"srt", "ass", "ssa", "vtt", "sub"}

// itemSubsState is the state of an item's subtitles on its details.
type itemSubsState struct {
	subs   task[*acquisitionv1.GetItemSubtitlesResponse]
	reload int
	// panels is the panel open under a subtitle, by its key: "sync",
	// "mods", "translate" or "delete".
	panels map[string]string
	busy   string           // what runs, by its action and subtitle's key
	errs   map[string]error // of what was done, by its action and subtitle's key
	// sync, mods and translate are a subtitle's panels' choices, by its key.
	references         map[string]string
	synced             map[string]*acquisitionv1.SyncSubtitleResponse
	mods               map[string]map[string]bool
	into               map[string]string
	translator         map[string]string
	queued             map[string]bool
	uploading          bool
	upload             subtitleUpload
	transcribing       bool
	transcribeInit     bool
	transcribeChosen   []string
	transcribeAdded    []string
	vocalSeparationOff bool
	transcribeJobID    string
	searching          bool
	language           string // the language searched in, empty for the profile's
	found              task[*acquisitionv1.SearchItemSubtitlesResponse]
	downloads          map[string]*grab
}

// subtitleUpload is a subtitle file chosen to upload.
type subtitleUpload struct {
	path, language string
	forced, hi     bool
}

// subtitleKey returns the key of an item's subtitle: its file, or its
// embedded stream's index.
func subtitleKey(s *acquisitionv1.ItemSubtitle) string {
	if s.GetPath() != "" {
		return s.GetPath()
	}
	return fmt.Sprint("stream-", s.GetStreamIndex())
}

// specName names a subtitle's language with its kind, as "English
// (Forced)".
func specName(s *acquisitionv1.SubtitleLanguageSpec) string {
	if s.GetLanguage() == "" {
		return style.T("itemsubs.unknown")
	}
	name := cmpOr(languageName(s.GetLanguage()), s.GetLanguage())
	switch {
	case s.GetForced():
		return style.T("itemsubs.forcedLanguage", "language", name)
	case s.GetHearingImpaired():
		return style.T("itemsubs.hiLanguage", "language", name)
	}
	return name
}

// itemSubtitles builds a movie's, JAV work's or episode's subtitles on its details,
// as the web UI's, for administrators: its subtitle profile and the
// languages it lacks; the subtitles it has, each synchronized, modified,
// translated, extracted or deleted; the providers' subtitles searched and
// downloaded; and a subtitle file uploaded.
func (a *App) itemSubtitles(st *itemSubsState, server string, it *libraryv1.Item) {
	k := it.GetKind()
	// A JAV work's subtitles are found as a movie's, by its code.
	if !a.isAdmin(server) || k != libraryv1.ItemKind_ITEM_KIND_MOVIE && k != libraryv1.ItemKind_ITEM_KIND_JAV && k != libraryv1.ItemKind_ITEM_KIND_EPISODE {
		return
	}
	colors := style.Colors()
	id := it.GetId()
	t := load(a, &st.subs, key("item-subtitles", server, id, a.generation, st.reload), func(ctx context.Context) (*acquisitionv1.GetItemSubtitlesResponse, error) {
		return a.subtitleService(server).GetItemSubtitles(ctx, acquisitionv1.GetItemSubtitlesRequest_builder{ItemId: &id}.Build())
	})
	// An item without a video file, as a missing episode, has no
	// subtitles to manage.
	if connect.CodeOf(t.err) == connect.CodeNotFound {
		return
	}
	data := t.value
	ui.Column().Style(mygostyle.Padding(4, style.Layout().Margin, 0), mygostyle.Gap(16)).Children(func() {
		style.Text(ui.Text(style.T("itemsubs.title")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
		ui.Column().Style(mygostyle.MaxWidth(768), mygostyle.Gap(24)).Children(func() {
			if t.err != nil {
				footnote(errorMessage(t.err), true)
			}
			if data == nil {
				return
			}
			group("profile", "", style.T("itemsubs.profileFooter"), func(g *settingsGroup) {
				g.row(style.T("itemsubs.profile"), "", nil, func() {
					secondaryText(cmpOr(data.GetProfile().GetName(), style.T("itemsubs.noProfile")))
				})
				if missing := data.GetMissing(); len(missing) > 0 {
					names := make([]string, len(missing))
					for i, m := range missing {
						names[i] = specName(m)
					}
					g.row(style.T("itemsubs.missing"), "", nil, func() {
						style.Text(ui.Text(strings.Join(names, ", ")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger)))
					})
				}
				g.divider()
				ui.Row().Key("actions").Style(mygostyle.Padding(12, 16), mygostyle.Gap(8), mygostyle.Wrap(true)).Children(func() {
					smallButton(style.T("itemsubs.search"), false, func() {
						st.searching, st.downloads = true, nil
						st.language = ""
						if len(data.GetMissing()) == 0 {
							st.language = discoverLanguage()
						}
						a.dirty()
					})
					smallButton(style.T("itemsubs.upload"), false, func() {
						st.uploading = !st.uploading
						a.dirty()
					})
					if data.GetTranscribable() {
						smallButton(style.T("itemsubs.transcribe"), false, func() {
							st.transcribing = !st.transcribing
							if st.transcribing && !st.transcribeInit {
								st.transcribeInit = true
								st.transcribeChosen = nil
								for _, it := range data.GetProfile().GetItems() {
									if !it.GetForced() && it.GetLanguage() != "" && !slices.Contains(st.transcribeChosen, it.GetLanguage()) {
										st.transcribeChosen = append(st.transcribeChosen, it.GetLanguage())
									}
								}
							}
							a.dirty()
						})
					}
				})
				if st.uploading {
					g.divider()
					ui.Column().Key("upload").Style(mygostyle.Padding(12, 16), mygostyle.Gap(12)).Children(func() { a.uploadSubtitle(st, server, id) })
				}
				if st.transcribing {
					g.divider()
					ui.Column().Key("transcribe").Style(mygostyle.Padding(12, 16), mygostyle.Gap(12)).Children(func() { a.transcribeSubtitle(st, server, id, data) })
				}
			})
			external := slices.DeleteFunc(slices.Clone(data.GetSubtitles()), func(s *acquisitionv1.ItemSubtitle) bool { return s.GetPath() == "" })
			group("present", style.T("itemsubs.present"), "", func(g *settingsGroup) {
				for _, s := range data.GetSubtitles() {
					g.divider()
					ui.Column().Key(subtitleKey(s)).Style(mygostyle.Padding(12, 16), mygostyle.Gap(8)).Children(func() { a.subtitleRow(st, server, id, s, external) })
				}
				if len(data.GetSubtitles()) == 0 {
					g.note(style.T("itemsubs.none"), false)
				}
			})
		})
	})
	if data != nil {
		a.subtitleSearchDialog(st, server, it, data.GetMissing())
	}
}

// subtitleAct runs a change of an item's subtitles in the background,
// keyed what, which shows busy until it ends and keeps its error; done
// runs on the main thread if it succeeded.
func (a *App) subtitleAct(st *itemSubsState, server, what string, fn func(ctx context.Context, s acquisitionv1connect.SubtitleServiceClient) error, done func()) {
	if st.errs == nil {
		st.errs = map[string]error{}
	}
	st.busy = what
	delete(st.errs, what)
	s := a.subtitleService(server)
	go func() {
		err := fn(a.ctx, s)
		a.opts.Update(func() {
			st.busy = ""
			if err != nil {
				st.errs[what] = err
				return
			}
			if done != nil {
				done()
			}
		})
	}()
}

// actionError builds the error of what was done, if it failed.
func (st *itemSubsState) actionError(what string) {
	if err := st.errs[what]; err != nil {
		footnote(errorMessage(err), true)
	}
}

// subtitleRow builds a subtitle the item has: its language, file or
// stream and codec, and its actions with their panels.
func (a *App) subtitleRow(st *itemSubsState, server, id string, s *acquisitionv1.ItemSubtitle, external []*acquisitionv1.ItemSubtitle) {
	colors := style.Colors()
	k := subtitleKey(s)
	if st.panels == nil {
		st.panels = map[string]string{}
	}
	toggle := func(p string) {
		if st.panels[k] == p {
			delete(st.panels, k)
		} else {
			st.panels[k] = p
		}
	}
	var detail []string
	if s.GetTitle() != "" {
		detail = append(detail, s.GetTitle())
	}
	if s.GetPath() != "" {
		detail = append(detail, path.Base(s.GetPath()))
	} else {
		detail = append(detail, style.T("itemsubs.embedded", "index", s.GetStreamIndex()))
	}
	detail = append(detail, strings.ToUpper(s.GetCodec()))
	if !s.GetCounted() {
		detail = append(detail, style.T("itemsubs.notCounted"))
	}
	if st.panels[k] == "delete" {
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			style.Text(ui.Text(style.T("itemsubs.deleteTitle", "name", path.Base(s.GetPath()))), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1))
			linkButton(style.T("action.cancel")).OnClick(func() {
				delete(st.panels, k)
				a.dirty()
			})
			dangerButton(style.T("itemsubs.delete"), st.busy == "delete"+k, func() {
				p := s.GetPath()
				a.subtitleAct(st, server, "delete"+k, func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
					_, err := svc.DeleteSubtitle(ctx, acquisitionv1.DeleteSubtitleRequest_builder{ItemId: &id, Path: &p}.Build())
					return err
				}, func() {
					delete(st.panels, k)
					st.reload++
				})
				a.dirty()
			})
		})
		st.actionError("delete" + k)
		return
	}
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.Basis(224), mygostyle.MinWidth(0)).Children(func() {
			style.Text(ui.Text(specName(s.GetLanguage())), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			footnote(joinDetail(detail...), false)
		})
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			plain := func(label string, onClick func()) {
				linkButton(label).OnClick(func() {
					onClick()
					a.dirty()
				})
			}
			if s.GetPath() != "" {
				plain(style.T("itemsubs.sync"), func() { toggle("sync") })
				plain(style.T("itemsubs.modify"), func() { toggle("mods") })
			} else if s.GetExtractable() {
				// Embedded subtitles on cloud storage are never extracted,
				// so neither extracted nor translated.
				label := style.T("itemsubs.extract")
				if st.busy == "extract"+k {
					label = "…"
				}
				plain(label, func() {
					if st.busy != "" {
						return
					}
					index, language := s.GetStreamIndex(), s.GetLanguage()
					a.subtitleAct(st, server, "extract"+k, func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
						_, err := svc.ExtractSubtitle(ctx, acquisitionv1.ExtractSubtitleRequest_builder{ItemId: &id, StreamIndex: &index, Language: language}.Build())
						return err
					}, func() { st.reload++ })
				})
			}
			if s.GetPath() != "" || s.GetExtractable() {
				plain(style.T("itemsubs.translate"), func() { toggle("translate") })
			}
			if s.GetPath() != "" {
				b := ui.ButtonBase().Key("delete").Style(mygostyle.Height(28), mygostyle.Padding(0, 8), mygostyle.Align(mygostyle.Center)).Label(style.T("itemsubs.delete"))
				b.Children(func() {
					style.Text(ui.Text(style.T("itemsubs.delete")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.Danger)))
				})
				b.OnClick(func() {
					st.panels[k] = "delete"
					a.dirty()
				})
			}
		})
	})
	st.actionError("extract" + k)
	switch st.panels[k] {
	case "sync":
		a.syncPanel(st, server, id, s, external)
	case "mods":
		a.modsPanel(st, server, id, s)
	case "translate":
		a.translatePanel(st, server, id, s)
	}
}

// inset builds a row of controls under a subtitle, on the inset fill.
func inset(fn func()) {
	ui.Column().Style(mygostyle.Padding(12), mygostyle.Gap(12), mygostyle.Radius(10), mygostyle.Background(style.Color(style.Colors().Fill))).Children(fn)
}

// syncPanel builds synchronizing a subtitle with the audio or another
// subtitle file.
func (a *App) syncPanel(st *itemSubsState, server, id string, s *acquisitionv1.ItemSubtitle, external []*acquisitionv1.ItemSubtitle) {
	k := subtitleKey(s)
	if st.references == nil {
		st.references = map[string]string{}
		st.synced = map[string]*acquisitionv1.SyncSubtitleResponse{}
	}
	paths := []string{""}
	labels := []string{style.T("itemsubs.audio")}
	for _, o := range external {
		if o.GetPath() != s.GetPath() {
			paths = append(paths, o.GetPath())
			labels = append(labels, specName(o.GetLanguage())+" · "+path.Base(o.GetPath()))
		}
	}
	inset(func() {
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			i := max(0, slices.Index(paths, st.references[k]))
			choose(style.T("itemsubs.reference"), &i, labels, func(i int) {
				st.references[k] = paths[i]
			})
			label := style.T("itemsubs.sync")
			if st.busy == "sync"+k {
				label = style.T("itemsubs.syncing")
			}
			// Named with the subtitle, as the row's Sync opening it shows the same.
			ui.PrimaryButton(label).Label(label + ", " + specName(s.GetLanguage())).Disabled(st.busy != "").OnClick(func() {
				p, ref := s.GetPath(), st.references[k]
				var res *acquisitionv1.SyncSubtitleResponse
				a.subtitleAct(st, server, "sync"+k, func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
					req := acquisitionv1.SyncSubtitleRequest_builder{ItemId: &id, Path: &p}
					if ref != "" {
						req.ReferencePath = &ref
					}
					r, err := svc.SyncSubtitle(ctx, req.Build())
					res = r
					return err
				}, func() { st.synced[k] = res })
				a.dirty()
			})
		})
		if r := st.synced[k]; r != nil {
			footnote(style.T("itemsubs.synced", "offset", r.GetOffsetMs(), "ratio", fmt.Sprintf("%.4f", r.GetRatio())), false)
		}
		st.actionError("sync" + k)
	})
}

// modsPanel builds applying modifications to a subtitle file.
func (a *App) modsPanel(st *itemSubsState, server, id string, s *acquisitionv1.ItemSubtitle) {
	k := subtitleKey(s)
	if st.mods == nil {
		st.mods = map[string]map[string]bool{}
	}
	if st.mods[k] == nil {
		st.mods[k] = map[string]bool{}
	}
	chosen := st.mods[k]
	inset(func() {
		for _, m := range subtitleMods {
			modKey := m[0]
			on := chosen[modKey]
			ui.Row().Key(modKey).Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				style.Text(ui.Text(style.T(m[1])), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().TextPrimary)), mygostyle.Grow(1))
				ui.Switch(bindBoolChange(&on, func(v bool) {
					chosen[modKey] = v
				}), "").Label(style.T(m[1]))
			})
		}
		var mods []string
		for _, m := range subtitleMods {
			if chosen[m[0]] {
				mods = append(mods, m[0])
			}
		}
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			label := style.T("itemsubs.apply")
			if st.busy == "mods"+k {
				label = "…"
			}
			ui.PrimaryButton(label).Disabled(len(mods) == 0 || st.busy != "").OnClick(func() {
				p := s.GetPath()
				a.subtitleAct(st, server, "mods"+k, func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
					_, err := svc.ModifySubtitle(ctx, acquisitionv1.ModifySubtitleRequest_builder{ItemId: &id, Path: &p, Mods: mods}.Build())
					return err
				}, func() {
					delete(st.panels, k)
					delete(st.mods, k)
				})
				a.dirty()
			})
			st.actionError("mods" + k)
		})
	})
}

// languageChoice builds a drop-down of the subtitle languages choosing
// *code, first naming the empty choice.
func (a *App) languageChoice(server, label, first string, code *string, onChange ...func(string)) {
	var codes, labels []string
	a.asItemServer(server, func() { codes, labels = a.subtitleLanguages(*code) })
	codes, labels = append([]string{""}, codes...), append([]string{first}, labels...)
	i := max(0, slices.Index(codes, *code))
	choose(label, &i, labels, func(i int) {
		*code = codes[i]
		if len(onChange) > 0 && onChange[0] != nil {
			onChange[0](*code)
		}
	})
}

// translatePanel builds translating a subtitle into another language, by
// the default translator, another or an AI model.
func (a *App) translatePanel(st *itemSubsState, server, id string, s *acquisitionv1.ItemSubtitle) {
	k := subtitleKey(s)
	if st.into == nil {
		st.into, st.translator, st.queued = map[string]string{}, map[string]string{}, map[string]bool{}
	}
	values := []string{""}
	labels := []string{style.T("itemsubs.settingsTranslator")}
	a.asItemServer(server, func() {
		for _, x := range a.subtitleTranslators().value.GetTranslators() {
			values = append(values, x.GetId())
			labels = append(labels, cmpOr(x.GetDisplayName(), x.GetName()))
		}
		for _, m := range a.aiModels().value {
			values = append(values, "ai/"+m.GetProvider()+"/"+m.GetId())
			labels = append(labels, cmpOr(m.GetName(), m.GetId())+" ("+m.GetProvider()+")")
		}
	})
	inset(func() {
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			into := st.into[k]
			a.languageChoice(server, style.T("itemsubs.into"), style.T("itemsubs.into"), &into, func(v string) {
				st.into[k] = v
			})
			i := max(0, slices.Index(values, st.translator[k]))
			choose(style.T("subtitles.translator"), &i, labels, func(i int) {
				st.translator[k] = values[i]
			})
			label := style.T("itemsubs.translate")
			switch {
			case st.queued[k]:
				label = style.T("itemsubs.translationQueued")
			case st.busy == "translate"+k:
				label = "…"
			}
			ui.PrimaryButton(label).Disabled(into == "" || st.busy != "" || st.queued[k]).OnClick(func() {
				req := acquisitionv1.TranslateSubtitleRequest_builder{
					ItemId: &id, Language: acquisitionv1.SubtitleLanguageSpec_builder{Language: &into}.Build(),
				}
				if p := s.GetPath(); p != "" {
					req.Path = &p
				} else {
					req.StreamIndex = new(s.GetStreamIndex())
				}
				if tr := st.translator[k]; tr != "" {
					req.Translator = &tr
				}
				a.subtitleAct(st, server, "translate"+k, func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
					_, err := svc.TranslateSubtitle(ctx, req.Build())
					return err
				}, func() { st.queued[k] = true })
				a.dirty()
			})
		})
		if st.queued[k] {
			footnote(style.T("itemsubs.translationFooter"), false)
		}
		st.actionError("translate" + k)
	})
}

// uploadSubtitle builds uploading a subtitle file: the file chosen, its
// language and whether it is forced or for the hearing impaired.
func (a *App) uploadSubtitle(st *itemSubsState, server, id string) {
	u := &st.upload
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(u.path)), ".")
	known := slices.Contains(subtitleFormats, format)
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		smallButton(style.T("itemsubs.chooseFile"), a.opts.ChooseFile == nil, func() {
			if p, err := a.opts.ChooseFile(style.T("itemsubs.file"), subtitleFormats); err == nil && p != "" {
				u.path = p
				a.dirty()
			}
		})
		if u.path != "" {
			secondaryText(filepath.Base(u.path))
		}
	})
	if u.path != "" && !known {
		footnote(style.T("itemsubs.badFormat"), true)
	}
	a.languageChoice(server, style.T("itemsubs.language"), style.T("itemsubs.language"), &u.language)
	for _, x := range []struct {
		label     string
		on, other *bool
	}{{style.T("subtitles.forced"), &u.forced, &u.hi}, {style.T("subtitles.hearingImpaired"), &u.hi, &u.forced}} {
		other := x.other
		ui.Row().Key(x.label).Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			style.Text(ui.Text(x.label), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().TextPrimary)), mygostyle.Grow(1))
			ui.Switch(bindBoolChange(x.on, func(v bool) {
				if v {
					*other = false
				}
			}), "").Label(x.label)
		})
	}
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("itemsubs.uploadAction")
		if st.busy == "upload" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(u.path == "" || u.language == "" || !known || st.busy != "").OnClick(func() {
			file := *u
			a.subtitleAct(st, server, "upload", func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
				data, err := os.ReadFile(file.path)
				if err != nil {
					return err
				}
				_, err = svc.UploadSubtitle(ctx, acquisitionv1.UploadSubtitleRequest_builder{
					ItemId: &id, Data: data, Format: &format,
					Language: acquisitionv1.SubtitleLanguageSpec_builder{Language: &file.language, Forced: &file.forced, HearingImpaired: &file.hi}.Build(),
				}.Build())
				return err
			}, func() {
				st.uploading, st.upload = false, subtitleUpload{}
				st.reload++
			})
			a.dirty()
		})
		st.actionError("upload")
	})
}

// transcribeSubtitle builds transcribing an item's audio by hand: in the
// language spoken, then translated into the languages chosen, its
// profile's at first.
func (a *App) transcribeSubtitle(st *itemSubsState, server, id string, data *acquisitionv1.GetItemSubtitlesResponse) {
	colors := style.Colors()
	footnote(style.T("itemsubs.transcribeFooter"), false)
	if data.GetCloud() {
		style.Text(ui.Text(style.T("itemsubs.transcribeCloud")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Warning)))
	}
	var wanted []string
	for _, it := range data.GetProfile().GetItems() {
		if !it.GetForced() && it.GetLanguage() != "" && !slices.Contains(wanted, it.GetLanguage()) {
			wanted = append(wanted, it.GetLanguage())
		}
	}
	all := slices.Clone(wanted)
	for _, l := range st.transcribeAdded {
		if !slices.Contains(all, l) {
			all = append(all, l)
		}
	}
	style.Text(ui.Text(style.T("itemsubs.translateTo")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
	for _, l := range all {
		lang := l
		name := cmpOr(languageName(lang), lang)
		on := slices.Contains(st.transcribeChosen, lang)
		ui.Row().Key("tr-"+lang).Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			style.Text(ui.Text(name), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1))
			ui.Switch(bindBoolChange(&on, func(v bool) {
				if v {
					if !slices.Contains(st.transcribeChosen, lang) {
						st.transcribeChosen = append(st.transcribeChosen, lang)
					}
				} else {
					st.transcribeChosen = slices.DeleteFunc(st.transcribeChosen, func(x string) bool { return x == lang })
				}
			}), "").Label(name)
		})
	}
	codes, labels := a.subtitleLanguages()
	addCodes, addLabels := []string{""}, []string{style.T("itemsubs.addLanguage")}
	for i, code := range codes {
		if code != "" && !slices.Contains(all, code) {
			addCodes = append(addCodes, code)
			addLabels = append(addLabels, labels[i])
		}
	}
	addIdx := 0
	choose(style.T("itemsubs.addLanguage"), &addIdx, addLabels, func(addIdx int) {
		if addLang := addCodes[addIdx]; addLang != "" {
			st.transcribeAdded = append(st.transcribeAdded, addLang)
			if !slices.Contains(st.transcribeChosen, addLang) {
				st.transcribeChosen = append(st.transcribeChosen, addLang)
			}
		}
	})
	vocalSep := !st.vocalSeparationOff
	ui.Switch(bindBoolChange(&vocalSep, func(v bool) {
		st.vocalSeparationOff = !v
	}), style.T("itemsubs.vocalSeparation")).Key("vocal-sep")
	footnote(style.T("itemsubs.vocalSeparationHelp"), false)
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("itemsubs.transcribe")
		switch {
		case st.transcribeJobID != "":
			label = style.T("itemsubs.translationQueued")
		case st.busy == "transcribe":
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(st.busy != "" || st.transcribeJobID != "").OnClick(func() {
			chosen := slices.Clone(st.transcribeChosen)
			useVocalSep := !st.vocalSeparationOff
			var jobID string
			a.subtitleAct(st, server, "transcribe", func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
				specs := make([]*acquisitionv1.SubtitleLanguageSpec, len(chosen))
				for i, lang := range chosen {
					l := lang
					specs[i] = acquisitionv1.SubtitleLanguageSpec_builder{Language: &l}.Build()
				}
				res, err := svc.TranscribeSubtitles(ctx, acquisitionv1.TranscribeSubtitlesRequest_builder{
					ItemId:          &id,
					TranslateTo:     specs,
					VocalSeparation: &useVocalSep,
				}.Build())
				if err != nil {
					return err
				}
				jobID = res.GetJobId()
				return nil
			}, func() {
				st.transcribeJobID = jobID
			})
			a.dirty()
		})
		st.actionError("transcribe")
	})
	if st.transcribeJobID != "" {
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			footnote(style.T("itemsubs.transcriptionFooter"), false)
			linkButton(style.T("itemsubs.transcriptionProgress")).OnClick(func() {
				a.settingsState.server = server
				a.router.Push(subtitlesPath("transcription", st.transcribeJobID))
				a.dirty()
			})
		})
	}
}

// subtitleSearchDialog builds the providers' subtitles of the item in a
// language, or those its profile wants, each downloaded in place.
func (a *App) subtitleSearchDialog(st *itemSubsState, server string, it *libraryv1.Item, missing []*acquisitionv1.SubtitleLanguageSpec) {
	if !st.searching {
		return
	}
	colors := style.Colors()
	id := it.GetId()
	specs := missing
	if st.language != "" {
		specs = []*acquisitionv1.SubtitleLanguageSpec{acquisitionv1.SubtitleLanguageSpec_builder{Language: new(st.language)}.Build()}
	}
	found := load(a, &st.found, key("subtitle-search", server, id, st.language), func(ctx context.Context) (*acquisitionv1.SearchItemSubtitlesResponse, error) {
		return a.subtitleService(server).SearchItemSubtitles(ctx, acquisitionv1.SearchItemSubtitlesRequest_builder{ItemId: &id, Languages: specs}.Build())
	})
	title := style.T("itemsubs.searchTitle", "name", it.GetName())
	w := min(960, a.contentWidth-64)
	ui.Dialog(bindBool(&st.searching), func(panel ui.Element) {
		panel.Style(mygostyle.MaxWidth(w + 48))
		ui.Column().Style(mygostyle.Width(w), mygostyle.MaxHeight(720), mygostyle.Gap(12)).Children(func() {
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				style.Text(ui.Text(title), style.Type().Title2).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1), mygostyle.Shrink(1))
				first := style.T("itemsubs.wantedLanguages")
				if len(missing) == 0 {
					first = style.T("itemsubs.language")
				}
				a.languageChoice(server, style.T("itemsubs.language"), first, &st.language, func(string) {
					st.downloads = nil
				})
				linkButton(style.T("keys.done")).OnClick(func() {
					st.searching = false
					a.dirty()
				})
			})
			for _, p := range found.value.GetFailedProviders() {
				footnote(style.T("itemsubs.providerFailed", "provider", p), true)
			}
			ui.Box().Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
			ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Shrink(1)).Children(func() {
				ui.Column().Children(func() {
					list := found.value.GetSubtitles()
					switch {
					case !found.loaded:
						secondaryText(style.T("itemsubs.searching"))
					case found.err != nil:
						footnote(errorMessage(found.err), true)
					case len(list) == 0:
						secondaryText(style.T("itemsubs.noResults"))
					}
					for i, r := range list {
						if i > 0 {
							ui.Box().Key(key("divider", i)).Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
						}
						a.subtitleResult(st, server, id, r)
					}
				})
			})
		})
	})
}

// subtitleResult builds a subtitle a provider has: its releases, language,
// score, provider, uploader and format, what it does not match, and
// downloading it.
func (a *App) subtitleResult(st *itemSubsState, server, id string, r *acquisitionv1.ScoredSubtitle) {
	colors := style.Colors()
	k := r.GetProvider() + "/" + r.GetSubtitleId()
	if st.downloads == nil {
		st.downloads = map[string]*grab{}
	}
	g := st.downloads[k]
	if g == nil {
		g = &grab{}
		st.downloads[k] = g
	}
	detail := []string{specName(r.GetLanguage()), style.T("itemsubs.score", "percent", r.GetPercent()), r.GetProvider(), r.GetUploader(), strings.ToUpper(r.GetFormat())}
	names := r.GetReleaseNames()
	ui.Row().Style(mygostyle.Padding(12, 0), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
			name := r.GetSubtitleId()
			if len(names) > 0 {
				name = names[0]
			}
			style.Text(ui.Text(name), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			if len(names) > 1 {
				footnote(strings.Join(names[1:], ", "), false)
			}
			footnote(joinDetail(detail...), false)
			if len(r.GetNotMatched()) > 0 {
				style.Text(ui.Text(style.T("itemsubs.notMatched", "fields", strings.Join(r.GetNotMatched(), ", "))), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)))
			}
			if r.GetBlocklisted() {
				footnote(style.T("itemsubs.blocklisted"), true)
			}
			if g.err != nil {
				footnote(errorMessage(g.err), true)
			}
		})
		label := style.T("itemsubs.download")
		switch {
		case g.done:
			label = style.T("itemsubs.downloaded")
		case g.busy:
			label = "…"
		}
		disabled := g.busy || g.done || !r.HasLanguage()
		doDownload := func() {
			if disabled {
				return
			}
			g.busy, g.err = true, nil
			a.dirty()
			provider, sub := r.GetProvider(), r.GetSubtitleId()
			go func() {
				_, err := a.subtitleService(server).DownloadItemSubtitle(a.ctx, acquisitionv1.DownloadItemSubtitleRequest_builder{
					ItemId: &id, Provider: &provider, SubtitleId: &sub, Language: r.GetLanguage(),
				}.Build())
				a.opts.Update(func() {
					g.busy, g.err, g.done = false, err, err == nil
					if err == nil {
						st.reload++
					}
				})
			}()
		}
		if r.GetBlocklisted() {
			smallButton(label, disabled, doDownload)
		} else {
			ui.PrimaryButton(label).Disabled(disabled).OnClick(doDownload)
		}
	})
}
