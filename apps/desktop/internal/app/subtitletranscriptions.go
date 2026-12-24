package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/types/known/timestamppb"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

const transcriptionPreviewLines = 30

func transcriptionJobColor(c *ui.Context, s acquisitionv1.SubtitleJobState) ui.Color {
	switch s {
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING:
		return ui.RGB(0x00, 0x7A, 0xFF)
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_SUCCEEDED:
		return ui.RGB(0x34, 0xC7, 0x59)
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED:
		return ui.RGB(0xFF, 0x3B, 0x30)
	default:
		return style.Color(style.Colors(c).TextTertiary)
	}
}

func transcriptionJobLabel(c *ui.Context, s acquisitionv1.SubtitleJobState) string {
	switch s {
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_PENDING:
		return style.T(c, "tasks.pending")
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING:
		return style.T(c, "tasks.running")
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_SUCCEEDED:
		return style.T(c, "tasks.succeeded")
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED:
		return style.T(c, "tasks.failed")
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_CANCELED:
		return style.T(c, "tasks.canceled")
	default:
		return style.T(c, "subtitles.cleared")
	}
}

func transcriptionStepColor(c *ui.Context, s acquisitionv1.SubtitleTranscriptionStepState) ui.Color {
	switch s {
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_RUNNING:
		return ui.RGB(0x00, 0x7A, 0xFF)
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_DONE:
		return ui.RGB(0x34, 0xC7, 0x59)
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_FAILED:
		return ui.RGB(0xFF, 0x3B, 0x30)
	default:
		return style.Color(style.Colors(c).Fill)
	}
}

func transcriptionStepLabel(c *ui.Context, s acquisitionv1.SubtitleTranscriptionStepState) string {
	switch s {
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_PENDING:
		return style.T(c, "tasks.pending")
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_RUNNING:
		return style.T(c, "tasks.running")
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_DONE:
		return style.T(c, "subtitles.stepDone")
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_FAILED:
		return style.T(c, "tasks.failed")
	default:
		return ""
	}
}

func currentTranscriptionStep(c *ui.Context, tr *acquisitionv1.SubtitleTranscription) (string, *acquisitionv1.SubtitleTranscriptionStep) {
	steps := []struct {
		name string
		step *acquisitionv1.SubtitleTranscriptionStep
	}{
		{style.T(c, "subtitles.stepAudio"), tr.GetAudio()},
		{style.T(c, "subtitles.stepLanguage"), tr.GetLanguage()},
		{style.T(c, "subtitles.stepTranscribe"), tr.GetTranscribe()},
		{style.T(c, "subtitles.stepProofread"), tr.GetProofread()},
		{style.T(c, "subtitles.stepSave"), tr.GetSave()},
	}
	for _, s := range steps {
		if s.step != nil &&
			s.step.GetState() != acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_DONE &&
			s.step.GetState() != acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_PENDING {
			return s.name, s.step
		}
	}
	return "", nil
}

func transcriptionSegments(c *ui.Context, s *acquisitionv1.SubtitleTranscriptionStep) string {
	if s.GetTotal() > 0 {
		return style.T(c, "subtitles.segments", "done", s.GetDone(), "total", s.GetTotal())
	}
	return style.T(c, "subtitles.segmentsRead", "done", s.GetDone())
}

func transcriptionTimeLeft(c *ui.Context, s *acquisitionv1.SubtitleTranscriptionStep, now time.Time) string {
	if s == nil ||
		s.GetState() != acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_RUNNING ||
		!s.HasStartTime() || s.GetTotal() <= 0 || s.GetDone() <= 0 || s.GetDone() >= s.GetTotal() {
		return ""
	}
	elapsed := now.Sub(s.GetStartTime().AsTime())
	if elapsed <= 0 {
		return ""
	}
	per := elapsed / time.Duration(s.GetDone())
	left := per * time.Duration(s.GetTotal()-s.GetDone())
	return style.T(c, "subtitles.timeLeft", "length", formatStepDuration(left))
}

func formatStepDuration(d time.Duration) string {
	sec := max(0, int(d/time.Second))
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	m := sec / 60
	s := sec % 60
	if m < 60 {
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%dh %dm", m/60, m%60)
}

func transcriptionClock(d time.Duration) string {
	sec := max(0, int(d/time.Second))
	return fmt.Sprintf("%d:%02d:%02d", sec/3600, (sec%3600)/60, sec%60)
}

func transcriptionAgo(c *ui.Context, ts *timestamppb.Timestamp) string {
	if ts == nil {
		return ""
	}
	return fromNow(c, ts.AsTime())
}

// subtitleTranscriptionsPage lists the subtitle transcriptions asked for by hand.
func (a *App) subtitleTranscriptionsPage(c *ui.Context) {
	st := &a.settingsState.admin.subtitles
	if st.trLimit <= 0 {
		st.trLimit = 50
	}
	a.backTo(c, style.T(c, "settings.subtitles"), subtitlesPath("", ""))
	sectionHeader(c, style.T(c, "subtitles.transcriptions"), style.T(c, "subtitles.transcriptionsDetail"))
	limit := int32(st.trLimit)
	list := adminTask(a, &st.transcriptions, key("subtitle-transcriptions", limit, st.trReload), func(ctx context.Context, s string) (*acquisitionv1.ListSubtitleTranscriptionsResponse, error) {
		return a.subtitleService(s).ListSubtitleTranscriptions(ctx, acquisitionv1.ListSubtitleTranscriptionsRequest_builder{Limit: &limit}.Build())
	})
	items := list.value.GetTranscriptions()
	hasActive := false
	for _, tr := range items {
		if tr.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_PENDING ||
			tr.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING {
			hasActive = true
			break
		}
	}
	if hasActive {
		a.pollSearch(&st.trPolling, func() { st.trReload++ })
	}
	group(c, "transcriptions", "", style.T(c, "subtitles.transcriptionsFooter"), func(g *settingsGroup) {
		for _, tr := range items {
			var parts []string
			parts = append(parts, transcriptionJobLabel(c, tr.GetState()))
			if tr.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING ||
				tr.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED {
				if stepName, step := currentTranscriptionStep(c, tr); step != nil {
					txt := stepName
					switch {
					case step == tr.GetAudio() && step.GetDone() > 0:
						txt += " (" + transcriptionSegments(c, step) + ")"
					case step == tr.GetTranscribe() && step.GetTotal() > 0:
						txt += " (" + style.T(c, "subtitles.segmentsTranscribed", "done", step.GetDone(), "total", step.GetTotal()) + ")"
					case step == tr.GetProofread() && step.GetTotal() > 0:
						txt += fmt.Sprintf(" (%d/%d)", step.GetDone(), step.GetTotal())
					}
					parts = append(parts, txt)
				}
			}
			if langs := tr.GetTranslateTo(); len(langs) > 0 {
				names := make([]string, len(langs))
				for i, l := range langs {
					names[i] = cmpOr(languageName(c, l.GetLanguage()), l.GetLanguage())
				}
				parts = append(parts, "→ "+strings.Join(names, ", "))
			}
			if tr.HasFinishTime() {
				parts = append(parts, transcriptionAgo(c, tr.GetFinishTime()))
			} else if tr.HasCreateTime() {
				parts = append(parts, transcriptionAgo(c, tr.GetCreateTime()))
			}
			detail := joinDetail(parts...)
			if tr.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED && tr.GetError() != "" {
				detail = joinDetail(detail, tr.GetError())
			}
			if g.link(tr.GetJobId(), "subtitles", transcriptionJobColor(c, tr.GetState()), cmpOr(tr.GetItemName(), style.T(c, "subtitles.itemGone")), detail, true) {
				a.router.Push(subtitlesPath("transcription", tr.GetJobId()))
			}
		}
		switch {
		case !list.loaded:
			g.block(func() { activityIndicator(c, 20, list.started) })
		case list.err != nil:
			g.note(errorMessage(c, list.err), true)
		case len(items) == 0:
			g.note(style.T(c, "subtitles.noTranscriptions"), false)
		}
		if int(list.value.GetTotal()) > len(items) {
			if g.addRow(style.T(c, "tasks.showMore")) {
				st.trLimit = min(100, st.trLimit+50)
			}
		}
	})
}

// subtitleTranscriptionPage shows one transcription job, its 5 steps
// (including AI proofreading), recent transcribed cues, and translations.
func (a *App) subtitleTranscriptionPage(c *ui.Context, id string) {
	st := &a.settingsState.admin.subtitles
	a.backTo(c, style.T(c, "subtitles.transcriptions"), subtitlesPath("transcriptions", ""))
	tr := adminTask(a, &st.transcription, key("subtitle-transcription", id, st.trReload), func(ctx context.Context, s string) (*acquisitionv1.SubtitleTranscription, error) {
		res, err := a.subtitleService(s).GetSubtitleTranscription(ctx, acquisitionv1.GetSubtitleTranscriptionRequest_builder{JobId: &id}.Build())
		return res.GetTranscription(), err
	})
	if tr.err != nil {
		sectionHeader(c, style.T(c, "subtitles.transcription"), "")
		if connect.CodeOf(tr.err) == connect.CodeNotFound {
			footnote(c, style.T(c, "subtitles.transcriptionGone"), true)
		} else {
			footnote(c, errorMessage(c, tr.err), true)
		}
		return
	}
	x := tr.value
	if x == nil {
		sectionHeader(c, style.T(c, "subtitles.transcription"), "")
		activityIndicator(c, 24, tr.started)
		return
	}
	running := x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_PENDING ||
		x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING
	failed := x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED ||
		x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_CANCELED
	if running {
		a.pollSearch(&st.trPolling, func() { st.trReload++ })
	}

	sectionHeader(c, cmpOr(x.GetItemName(), style.T(c, "subtitles.itemGone")), "")
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if failed || x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_SUCCEEDED {
			label := style.T(c, "subtitles.transcribeAgain")
			if failed {
				label = style.T(c, "subtitles.retry")
			}
			if st.busy == "retry" {
				label = "…"
			}
			var clicked bool
			if failed {
				clicked = ui.PrimaryButton(c, label).Disabled(st.busy != "").Clicked()
			} else {
				clicked = smallButton(c, label, st.busy != "")
			}
			if clicked {
				jobID := x.GetJobId()
				var nextID string
				a.subtitleAction("retry", func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
					res, err := svc.RetrySubtitleTranscription(ctx, acquisitionv1.RetrySubtitleTranscriptionRequest_builder{JobId: &jobID}.Build())
					if err != nil {
						return err
					}
					nextID = res.GetJobId()
					return nil
				}, func() {
					st.trReload++
					a.router.Push(subtitlesPath("transcription", nextID))
				})
			}
		}
		if running && !st.confirming {
			label := style.T(c, "subtitles.cancelTranscription")
			if st.busy == "cancel" {
				label = "…"
			}
			if smallButton(c, label, st.busy != "") {
				st.confirming = true
			}
		}
		if running && st.confirming {
			if smallButton(c, style.T(c, "keys.cancel"), st.busy != "") {
				st.confirming = false
			}
			if ui.PrimaryButton(c, style.T(c, "subtitles.cancelTranscription")).Disabled(st.busy != "").Clicked() {
				jobID := x.GetJobId()
				a.subtitleAction("cancel", func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
					_, err := svc.CancelSubtitleTranscription(ctx, acquisitionv1.CancelSubtitleTranscriptionRequest_builder{JobId: &jobID}.Build())
					return err
				}, func() {
					st.confirming = false
					st.trReload++
				})
			}
		}
	})
	if st.err != nil {
		footnote(c, errorMessage(c, st.err), true)
	}

	now := time.Now()
	group(c, "status", "", "", func(g *settingsGroup) {
		g.row(style.T(c, "subtitles.state"), "", nil, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(8).Height(8).Radius(4).Background(transcriptionJobColor(c, x.GetState()))
				secondaryText(c, transcriptionJobLabel(c, x.GetState()))
			})
		})
		if x.HasCreateTime() {
			g.row(style.T(c, "subtitles.asked"), "", nil, func() { secondaryText(c, transcriptionAgo(c, x.GetCreateTime())) })
		}
		if x.HasFinishTime() {
			g.row(style.T(c, "subtitles.stepDone"), "", nil, func() { secondaryText(c, transcriptionAgo(c, x.GetFinishTime())) })
		}
		if failed && x.GetError() != "" {
			g.note(x.GetError(), true)
		}
	})

	stepRow := func(g *settingsGroup, name string, s *acquisitionv1.SubtitleTranscriptionStep, detail string) {
		g.row(name, detail, nil, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(8).Height(8).Radius(4).Background(transcriptionStepColor(c, s.GetState()))
				secondaryText(c, transcriptionStepLabel(c, s.GetState()))
			})
		})
	}
	audio := x.GetAudio()
	audioDetail := ""
	if audio != nil && (audio.GetDone() > 0 || audio.GetTotal() > 0) {
		audioDetail = joinDetail(transcriptionSegments(c, audio), transcriptionTimeLeft(c, audio, now))
	}
	lang := x.GetLanguage()
	langDetail := ""
	if lang.GetDetail() != "" {
		langDetail = cmpOr(languageName(c, lang.GetDetail()), lang.GetDetail())
	}
	transcribe := x.GetTranscribe()
	trSegs := ""
	if transcribe != nil && transcribe.GetTotal() > 0 {
		trSegs = style.T(c, "subtitles.segmentsTranscribed", "done", transcribe.GetDone(), "total", transcribe.GetTotal())
	}
	trDetail := joinDetail(trSegs, transcribe.GetDetail(), transcriptionTimeLeft(c, transcribe, now))

	proofread := x.GetProofread()
	prCount := ""
	if proofread != nil && proofread.GetTotal() > 0 {
		prCount = fmt.Sprintf("%d/%d", proofread.GetDone(), proofread.GetTotal())
	}
	prDetail := joinDetail(prCount, proofread.GetDetail(), transcriptionTimeLeft(c, proofread, now))

	save := x.GetSave()
	group(c, "steps", style.T(c, "subtitles.steps"), "", func(g *settingsGroup) {
		stepRow(g, style.T(c, "subtitles.stepAudio"), audio, audioDetail)
		stepRow(g, style.T(c, "subtitles.stepLanguage"), lang, langDetail)
		stepRow(g, style.T(c, "subtitles.stepTranscribe"), transcribe, trDetail)
		stepRow(g, style.T(c, "subtitles.stepProofread"), proofread, prDetail)
		stepRow(g, style.T(c, "subtitles.stepSave"), save, save.GetDetail())
	})

	if cues := x.GetCues(); len(cues) > 0 {
		start := max(0, len(cues)-transcriptionPreviewLines)
		group(c, "cues", style.T(c, "subtitles.preview"), style.T(c, "subtitles.previewFooter"), func(g *settingsGroup) {
			for i, cue := range cues[start:] {
				g.divider()
				ui.Row(c.Key(key("cue", start+i))).Padding(6, 16).Gap(12).Children(func() {
					secondaryText(c, transcriptionClock(cue.GetStart().AsDuration()))
					style.Text(ui.Text(c, cue.GetText()), style.Type(c).Callout).TextColor(style.Color(style.Colors(c).TextPrimary)).Grow(1).Shrink(1)
				})
			}
		})
	}

	if trs := x.GetTranslations(); len(trs) > 0 {
		group(c, "translations", style.T(c, "subtitles.translationsOf"), "", func(g *settingsGroup) {
			for _, t := range trs {
				langName := cmpOr(languageName(c, t.GetLanguage().GetLanguage()), t.GetLanguage().GetLanguage())
				g.row(langName, t.GetError(), nil, func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Width(8).Height(8).Radius(4).Background(transcriptionJobColor(c, t.GetState()))
						secondaryText(c, transcriptionJobLabel(c, t.GetState()))
					})
				})
			}
		})
	}
}
