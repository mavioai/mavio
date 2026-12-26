package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/types/known/timestamppb"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

const transcriptionPreviewLines = 30

func transcriptionJobColor(s acquisitionv1.SubtitleJobState) mygostyle.Color {
	switch s {
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING:
		return mygostyle.RGB(0x00, 0x7A, 0xFF)
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_SUCCEEDED:
		return mygostyle.RGB(0x34, 0xC7, 0x59)
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED:
		return mygostyle.RGB(0xFF, 0x3B, 0x30)
	default:
		return style.Color(style.Colors().TextTertiary)
	}
}

func transcriptionJobLabel(s acquisitionv1.SubtitleJobState) string {
	switch s {
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_PENDING:
		return style.T("tasks.pending")
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING:
		return style.T("tasks.running")
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_SUCCEEDED:
		return style.T("tasks.succeeded")
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED:
		return style.T("tasks.failed")
	case acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_CANCELED:
		return style.T("tasks.canceled")
	default:
		return style.T("subtitles.cleared")
	}
}

func transcriptionStepColor(s acquisitionv1.SubtitleTranscriptionStepState) mygostyle.Color {
	switch s {
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_RUNNING:
		return mygostyle.RGB(0x00, 0x7A, 0xFF)
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_DONE:
		return mygostyle.RGB(0x34, 0xC7, 0x59)
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_FAILED:
		return mygostyle.RGB(0xFF, 0x3B, 0x30)
	default:
		return style.Color(style.Colors().Fill)
	}
}

func transcriptionStepLabel(s acquisitionv1.SubtitleTranscriptionStepState) string {
	switch s {
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_PENDING:
		return style.T("tasks.pending")
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_RUNNING:
		return style.T("tasks.running")
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_DONE:
		return style.T("subtitles.stepDone")
	case acquisitionv1.SubtitleTranscriptionStepState_SUBTITLE_TRANSCRIPTION_STEP_STATE_FAILED:
		return style.T("tasks.failed")
	default:
		return ""
	}
}

func currentTranscriptionStep(tr *acquisitionv1.SubtitleTranscription) (string, *acquisitionv1.SubtitleTranscriptionStep) {
	steps := []struct {
		name string
		step *acquisitionv1.SubtitleTranscriptionStep
	}{
		{style.T("subtitles.stepAudio"), tr.GetAudio()},
		{style.T("subtitles.stepLanguage"), tr.GetLanguage()},
		{style.T("subtitles.stepTranscribe"), tr.GetTranscribe()},
		{style.T("subtitles.stepProofread"), tr.GetProofread()},
		{style.T("subtitles.stepSave"), tr.GetSave()},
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

func transcriptionSegments(s *acquisitionv1.SubtitleTranscriptionStep) string {
	if s.GetTotal() > 0 {
		return style.T("subtitles.segments", "done", s.GetDone(), "total", s.GetTotal())
	}
	return style.T("subtitles.segmentsRead", "done", s.GetDone())
}

func transcriptionTimeLeft(s *acquisitionv1.SubtitleTranscriptionStep, now time.Time) string {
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
	return style.T("subtitles.timeLeft", "length", formatStepDuration(left))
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

func transcriptionAgo(ts *timestamppb.Timestamp) string {
	if ts == nil {
		return ""
	}
	return fromNow(ts.AsTime())
}

// subtitleTranscriptionsPage lists the subtitle transcriptions asked for by hand.
func (a *App) subtitleTranscriptionsPage() {
	st := &a.settingsState.admin.subtitles
	if st.trLimit <= 0 {
		st.trLimit = 50
	}
	a.backTo(style.T("settings.subtitles"), subtitlesPath("", ""))
	sectionHeader(style.T("subtitles.transcriptions"), style.T("subtitles.transcriptionsDetail"))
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
	group("transcriptions", "", style.T("subtitles.transcriptionsFooter"), func(g *settingsGroup) {
		for _, tr := range items {
			var parts []string
			parts = append(parts, transcriptionJobLabel(tr.GetState()))
			if tr.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING ||
				tr.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED {
				if stepName, step := currentTranscriptionStep(tr); step != nil {
					txt := stepName
					switch {
					case step == tr.GetAudio() && step.GetDone() > 0:
						txt += " (" + transcriptionSegments(step) + ")"
					case step == tr.GetTranscribe() && step.GetTotal() > 0:
						txt += " (" + style.T("subtitles.segmentsTranscribed", "done", step.GetDone(), "total", step.GetTotal()) + ")"
					case step == tr.GetProofread() && step.GetTotal() > 0:
						txt += fmt.Sprintf(" (%d/%d)", step.GetDone(), step.GetTotal())
					}
					parts = append(parts, txt)
				}
			}
			if langs := tr.GetTranslateTo(); len(langs) > 0 {
				names := make([]string, len(langs))
				for i, l := range langs {
					names[i] = cmpOr(languageName(l.GetLanguage()), l.GetLanguage())
				}
				parts = append(parts, "→ "+strings.Join(names, ", "))
			}
			if tr.HasFinishTime() {
				parts = append(parts, transcriptionAgo(tr.GetFinishTime()))
			} else if tr.HasCreateTime() {
				parts = append(parts, transcriptionAgo(tr.GetCreateTime()))
			}
			detail := joinDetail(parts...)
			if tr.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED && tr.GetError() != "" {
				detail = joinDetail(detail, tr.GetError())
			}
			jobID := tr.GetJobId()
			g.link(jobID, "subtitles", transcriptionJobColor(tr.GetState()), cmpOr(tr.GetItemName(), style.T("subtitles.itemGone")), detail, true, func() {
				a.router.Push(subtitlesPath("transcription", jobID))
			})
		}
		switch {
		case !list.loaded:
			g.block(func() { activityIndicator(20, list.started) })
		case list.err != nil:
			g.note(errorMessage(list.err), true)
		case len(items) == 0:
			g.note(style.T("subtitles.noTranscriptions"), false)
		}
		if int(list.value.GetTotal()) > len(items) {
			g.addRow(style.T("tasks.showMore"), func() {
				st.trLimit = min(100, st.trLimit+50)
			})
		}
	})
}

// subtitleTranscriptionPage shows one transcription job, its 5 steps
// (including AI proofreading), recent transcribed cues, and translations.
func (a *App) subtitleTranscriptionPage(id string) {
	st := &a.settingsState.admin.subtitles
	a.backTo(style.T("subtitles.transcriptions"), subtitlesPath("transcriptions", ""))
	tr := adminTask(a, &st.transcription, key("subtitle-transcription", id, st.trReload), func(ctx context.Context, s string) (*acquisitionv1.SubtitleTranscription, error) {
		res, err := a.subtitleService(s).GetSubtitleTranscription(ctx, acquisitionv1.GetSubtitleTranscriptionRequest_builder{JobId: &id}.Build())
		return res.GetTranscription(), err
	})
	if tr.err != nil {
		sectionHeader(style.T("subtitles.transcription"), "")
		if connect.CodeOf(tr.err) == connect.CodeNotFound {
			footnote(style.T("subtitles.transcriptionGone"), true)
		} else {
			footnote(errorMessage(tr.err), true)
		}
		return
	}
	x := tr.value
	if x == nil {
		sectionHeader(style.T("subtitles.transcription"), "")
		activityIndicator(24, tr.started)
		return
	}
	running := x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_PENDING ||
		x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_RUNNING
	failed := x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_FAILED ||
		x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_CANCELED
	if running {
		a.pollSearch(&st.trPolling, func() { st.trReload++ })
	}

	sectionHeader(cmpOr(x.GetItemName(), style.T("subtitles.itemGone")), "")
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		if failed || x.GetState() == acquisitionv1.SubtitleJobState_SUBTITLE_JOB_STATE_SUCCEEDED {
			label := style.T("subtitles.transcribeAgain")
			if failed {
				label = style.T("subtitles.retry")
			}
			if st.busy == "retry" {
				label = "…"
			}
			retry := func() {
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
				a.dirty()
			}
			if failed {
				ui.PrimaryButton(label).Disabled(st.busy != "").OnClick(retry)
			} else {
				smallButton(label, st.busy != "", retry)
			}
		}
		if running && !st.confirming {
			label := style.T("subtitles.cancelTranscription")
			if st.busy == "cancel" {
				label = "…"
			}
			smallButton(label, st.busy != "", func() {
				st.confirming = true
				a.dirty()
			})
		}
		if running && st.confirming {
			smallButton(style.T("keys.cancel"), st.busy != "", func() {
				st.confirming = false
				a.dirty()
			})
			ui.PrimaryButton(style.T("subtitles.cancelTranscription")).Disabled(st.busy != "").OnClick(func() {
				jobID := x.GetJobId()
				a.subtitleAction("cancel", func(ctx context.Context, svc acquisitionv1connect.SubtitleServiceClient) error {
					_, err := svc.CancelSubtitleTranscription(ctx, acquisitionv1.CancelSubtitleTranscriptionRequest_builder{JobId: &jobID}.Build())
					return err
				}, func() {
					st.confirming = false
					st.trReload++
				})
				a.dirty()
			})
		}
	})
	if st.err != nil {
		footnote(errorMessage(st.err), true)
	}

	now := time.Now()
	group("status", "", "", func(g *settingsGroup) {
		g.row(style.T("subtitles.state"), "", nil, func() {
			ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Box().Style(mygostyle.Width(8), mygostyle.Height(8), mygostyle.Radius(4), mygostyle.Background(transcriptionJobColor(x.GetState())))
				secondaryText(transcriptionJobLabel(x.GetState()))
			})
		})
		if x.HasCreateTime() {
			g.row(style.T("subtitles.asked"), "", nil, func() { secondaryText(transcriptionAgo(x.GetCreateTime())) })
		}
		if x.HasFinishTime() {
			g.row(style.T("subtitles.stepDone"), "", nil, func() { secondaryText(transcriptionAgo(x.GetFinishTime())) })
		}
		if failed && x.GetError() != "" {
			g.note(x.GetError(), true)
		}
	})

	stepRow := func(g *settingsGroup, name string, s *acquisitionv1.SubtitleTranscriptionStep, detail string) {
		g.row(name, detail, nil, func() {
			ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Box().Style(mygostyle.Width(8), mygostyle.Height(8), mygostyle.Radius(4), mygostyle.Background(transcriptionStepColor(s.GetState())))
				secondaryText(transcriptionStepLabel(s.GetState()))
			})
		})
	}
	audio := x.GetAudio()
	audioDetail := ""
	if audio != nil && (audio.GetDone() > 0 || audio.GetTotal() > 0) {
		audioDetail = joinDetail(transcriptionSegments(audio), transcriptionTimeLeft(audio, now))
	}
	lang := x.GetLanguage()
	langDetail := ""
	if lang.GetDetail() != "" {
		langDetail = cmpOr(languageName(lang.GetDetail()), lang.GetDetail())
	}
	transcribe := x.GetTranscribe()
	trSegs := ""
	if transcribe != nil && transcribe.GetTotal() > 0 {
		trSegs = style.T("subtitles.segmentsTranscribed", "done", transcribe.GetDone(), "total", transcribe.GetTotal())
	}
	trDetail := joinDetail(trSegs, transcribe.GetDetail(), transcriptionTimeLeft(transcribe, now))

	proofread := x.GetProofread()
	prCount := ""
	if proofread != nil && proofread.GetTotal() > 0 {
		prCount = fmt.Sprintf("%d/%d", proofread.GetDone(), proofread.GetTotal())
	}
	prDetail := joinDetail(prCount, proofread.GetDetail(), transcriptionTimeLeft(proofread, now))

	save := x.GetSave()
	group("steps", style.T("subtitles.steps"), "", func(g *settingsGroup) {
		stepRow(g, style.T("subtitles.stepAudio"), audio, audioDetail)
		stepRow(g, style.T("subtitles.stepLanguage"), lang, langDetail)
		stepRow(g, style.T("subtitles.stepTranscribe"), transcribe, trDetail)
		stepRow(g, style.T("subtitles.stepProofread"), proofread, prDetail)
		stepRow(g, style.T("subtitles.stepSave"), save, save.GetDetail())
	})

	if cues := x.GetCues(); len(cues) > 0 {
		start := max(0, len(cues)-transcriptionPreviewLines)
		group("cues", style.T("subtitles.preview"), style.T("subtitles.previewFooter"), func(g *settingsGroup) {
			for i, cue := range cues[start:] {
				g.divider()
				ui.Row().Key(key("cue", start+i)).Style(mygostyle.Padding(6, 16), mygostyle.Gap(12)).Children(func() {
					secondaryText(transcriptionClock(cue.GetStart().AsDuration()))
					style.Text(ui.Text(cue.GetText()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().TextPrimary)), mygostyle.Grow(1), mygostyle.Shrink(1))
				})
			}
		})
	}

	if trs := x.GetTranslations(); len(trs) > 0 {
		group("translations", style.T("subtitles.translationsOf"), "", func(g *settingsGroup) {
			for _, t := range trs {
				langName := cmpOr(languageName(t.GetLanguage().GetLanguage()), t.GetLanguage().GetLanguage())
				g.row(langName, t.GetError(), nil, func() {
					ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
						ui.Box().Style(mygostyle.Width(8), mygostyle.Height(8), mygostyle.Radius(4), mygostyle.Background(transcriptionJobColor(t.GetState())))
						secondaryText(transcriptionJobLabel(t.GetState()))
					})
				})
			}
		})
	}
}
