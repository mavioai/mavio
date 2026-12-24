package app

import (
	"context"
	"slices"
	"strconv"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	authv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/auth/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/auth/v1/authv1connect"
	playbackv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1/playbackv1connect"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// serverSettingsState is the state of the sections of the server's
// settings: General, API Keys and Transcoding.
type serverSettingsState struct {
	settings    task[*systemv1.GeneralSettings]
	transcode   task[*playbackv1.GetTranscodingSettingsResponse]
	outbound    task[*systemv1.OutboundProxies]
	catalogs    task[[]string]
	plugins     task[[]*systemv1.Plugin]
	keys        task[[]*authv1.ApiKey]
	general     generalForm
	transcoding transcodingForm
	apiKeys     apiKeysForm
	busy        string // the change being made
}

// generalDraft is the General section as edited.
type generalDraft struct {
	name, language, country string
	idleDays                float64
	resetPlugin             string
	baseURL                 string
	httpsPort               float64
	certificate, key        string
	discovery, relay        bool
}

// generalForm is the General section's draft, as loaded and as edited.
type generalForm struct {
	from         *systemv1.GeneralSettings // the settings drafted from
	draft, saved generalDraft
	notice       string
	err          error
}

// transcodingDraft is the Transcoding section as edited: the fields of
// TranscodingSettings, numbers as the inputs edit them.
type transcodingDraft struct {
	acceleration              playbackv1.HardwareAcceleration
	hardwareEncoding          bool
	preset                    string
	avcCRF, hevcCRF, threads  float64
	tonemap, tonemapRange     string
	tonemapDesat, tonemapPeak float64
	deinterlace               string
	doubleRate, crop          bool
	downmixBoost              float64
	folder                    string
}

// transcodingForm is the Transcoding section's draft.
type transcodingForm struct {
	from         *playbackv1.TranscodingSettings
	draft, saved transcodingDraft
	notice       string
	err          error
}

// apiKeysForm is the API Keys section's state: the dialog making a key,
// with its name and then the key made, whose token shows once, and the
// key being revoked.
type apiKeysForm struct {
	creating       bool   // the dialog making a key is open
	name           string // the new key's name
	madeName, made string // the token made, shown in the dialog
	copied         bool
	revoking       *authv1.ApiKey
	confirming     bool
	err            error
	// closing asks before the dialog closes with a name typed.
	closing closeGuard
}

// newKeyDialog builds the dialog making an API key: its name, then
// its token, shown this once until the dialog closes; create makes it.
func (a *App) newKeyDialog(busy bool, create func()) {
	c := ui.Current()
	f := &a.settingsState.admin.server.apiKeys
	if f.made != "" {
		formDialog(&f.creating, nil, style.T("keys.madeTitle", "name", f.madeName), func() {
			footnote(style.T("keys.madeFooter"), false)
			ui.Box().Style(mygostyle.Padding(8, 12), mygostyle.Radius(8), mygostyle.Background(style.Color(style.Colors().Surface))).Children(func() {
				style.Text(ui.Text(f.made), style.Type().Callout).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(style.Color(style.Colors().TextPrimary))).Selectable()
			})
		}, func() {
			label := style.T("keys.copy")
			if f.copied {
				label = style.T("users.copied")
			}
			secondaryButton("", label).OnClick(func() {
				c.WriteClipboard(f.made)
				f.copied = true
				a.dirty()
			})
			ui.PrimaryButton(style.T("keys.done")).OnClick(func() {
				f.creating = false
				a.dirty()
			})
		})
	} else {
		nameSig := bindString(&f.name)
		valid := func() bool {
			name := strings.TrimSpace(nameSig.Get())
			return name != "" && len([]rune(name)) <= 100
		}
		f.closing.changed = strings.TrimSpace(f.name) != ""
		ui.Watch(nameSig.Get, func(v, _ string) {
			f.closing.changed = strings.TrimSpace(v) != ""
		})
		formDialog(&f.creating, &f.closing, style.T("keys.new"), func() {
			footnote(style.T("keys.createFooter"), false)
			group("fields", "", "", func(g *settingsGroup) {
				g.row(style.T("keys.name"), "", nil, func() {
					ui.TextInput(nameSig).OnSubmit(func() {
						if valid() && !busy {
							create()
							a.dirty()
						}
					}).Style(mygostyle.Width(240)).Label(style.T("keys.name"))
				})
			})
			if f.err != nil {
				footnote(errorMessage(f.err), true)
			}
		}, func() {
			secondaryButton("", style.T("action.cancel")).OnClick(func() {
				f.creating = false
				a.dirty()
			})
			label := style.T("keys.create")
			if busy {
				label = "…"
			}
			ui.PrimaryButton(label).Disabled(func() bool { return !valid() || busy }).OnClick(func() {
				create()
				a.dirty()
			})
		})
	}
	if !f.creating {
		f.made, f.name, f.err = "", "", nil
	}
}

func (a *App) authService(id string) authv1connect.AuthServiceClient {
	return authv1connect.NewAuthServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) pluginService(id string) systemv1connect.PluginManagementServiceClient {
	return systemv1connect.NewPluginManagementServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) playbackService(id string) playbackv1connect.PlaybackServiceClient {
	return playbackv1connect.NewPlaybackServiceClient(a.connectHTTP(), serverURL(id))
}

// generalSettings loads the general settings of the server chosen.
func (a *App) generalSettings() *task[*systemv1.GeneralSettings] {
	ss := &a.settingsState.admin.server
	return adminTask(a, &ss.settings, "general-settings", func(ctx context.Context, s string) (*systemv1.GeneralSettings, error) {
		res, err := a.systemService(s).GetGeneralSettings(ctx, &systemv1.GetGeneralSettingsRequest{})
		return res.GetSettings(), err
	})
}

// transcodingSettings loads the transcoding settings of the server
// chosen, with the accelerations its ffmpeg supports.
func (a *App) transcodingSettings() *task[*playbackv1.GetTranscodingSettingsResponse] {
	ss := &a.settingsState.admin.server
	return adminTask(a, &ss.transcode, "transcoding-settings", func(ctx context.Context, s string) (*playbackv1.GetTranscodingSettingsResponse, error) {
		return a.playbackService(s).GetTranscodingSettings(ctx, &playbackv1.GetTranscodingSettingsRequest{})
	})
}

// saveSettings runs save, which replaces a group of the server's
// settings, in the background; done takes its error on the main thread.
func (a *App) saveSettings(save func(ctx context.Context, server string) error, done func(err error)) {
	ss := &a.settingsState.admin.server
	ss.busy = "save"
	server := a.chosenServer().GetId()
	go func() {
		err := save(a.ctx, server)
		a.opts.Update(func() {
			ss.busy = ""
			if err == nil {
				a.settingsState.admin.reload++
			}
			done(err)
		})
	}()
}

// saveRow builds a section's Save, its notice once saved and the error
// of saving. Leaving the section while changed asks first, and discard
// drops the changes.
func (a *App) saveRow(changed bool, discard func(), notice string, err error, save func()) {
	a.guardUnsaved(changed, discard)
	busy := a.settingsState.admin.server.busy != ""
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("action.save")
		if busy {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!changed || busy).OnClick(func() {
			save()
			a.dirty()
		})
		if notice != "" && !changed {
			secondaryText(style.T(notice))
		}
		if err != nil {
			dangerText(errorMessage(err))
		}
	})
}

func generalDraftOf(s *systemv1.GeneralSettings) generalDraft {
	n := s.GetNetwork()
	return generalDraft{
		name: n.GetServerName(), language: s.GetMetadata().GetPreferredLanguage(), country: s.GetMetadata().GetCountry(),
		idleDays: float64(s.GetSessionIdleDays()), resetPlugin: s.GetPasswordResetPlugin(),
		baseURL: n.GetBaseUrl(), httpsPort: float64(n.GetHttpsPort()), certificate: n.GetCertificatePath(), key: n.GetKeyPath(),
		discovery: n.GetLocalDiscovery(), relay: n.GetRelay(),
	}
}

// generalSection builds the server's name, the language and country of
// its metadata, how long devices stay signed in, the plugin that resets
// forgotten passwords, and how it is reached.
func (a *App) generalSection() {
	ss := &a.settingsState.admin.server
	f := &ss.general
	sectionHeader(style.T("settings.general"), "")
	t := a.generalSettings()
	if taskStatus(t, func() { ss.settings.key = "" }, nil) {
		return
	}
	if s := t.value; s != f.from && (f.from == nil || f.draft == f.saved) {
		f.from, f.draft, f.saved = s, generalDraftOf(s), generalDraftOf(s)
	}
	d := &f.draft
	server := a.chosenServer().GetId()
	mavioDev := a.account != nil
	text := func(value *string, label, detail, placeholder string) func(g *settingsGroup) {
		return func(g *settingsGroup) {
			g.row(label, detail, nil, func() {
				ui.TextInput(bindStringDirty(value)).Placeholder(placeholder).Style(mygostyle.Width(288)).Label(label)
			})
		}
	}
	group("general", "", "", func(g *settingsGroup) {
		text(&d.name, style.T("general.name"), style.T("general.nameDetail"), "")(g)
		g.row(style.T("general.language"), style.T("general.languageDetail"), nil, func() {
			codes, labels := []string{""}, []string{style.T("general.languageDefault")}
			for _, l := range a.languages(server) {
				if l.GetCode() != "" && !slices.Contains(codes, l.GetCode()) {
					codes, labels = append(codes, l.GetCode()), append(labels, cmpOr(languageName(l.GetCode()), l.GetName()))
				}
			}
			if !slices.Contains(codes, d.language) {
				codes, labels = append(codes, d.language), append(labels, languageName(d.language))
			}
			i := slices.Index(codes, d.language)
			choose(style.T("general.language"), &i, labels, func(i int) {
				d.language = codes[i]
			})
		})
		g.row(style.T("general.country"), style.T("general.countryDetail"), nil, func() {
			codes, labels := []string{""}, []string{style.T("general.countryDefault")}
			for _, x := range a.countries(server) {
				if x.GetCode() != "" && !slices.Contains(codes, x.GetCode()) {
					codes, labels = append(codes, x.GetCode()), append(labels, regionName(x.GetCode()))
				}
			}
			if !slices.Contains(codes, d.country) {
				codes, labels = append(codes, d.country), append(labels, regionName(d.country))
			}
			i := slices.Index(codes, d.country)
			choose(style.T("general.country"), &i, labels, func(i int) {
				d.country = codes[i]
			})
		})
	})
	group("sign-in", style.T("general.signIn"), "", func(g *settingsGroup) {
		g.row(style.T("general.idleDays"), style.T("general.idleDaysDetail"), nil, func() {
			ui.NumberInput(bindFloat(&d.idleDays), 1, 3650, 1).Label(style.T("general.idleDays"))
		})
		if mavioDev {
			return
		}
		plugins := adminTask(a, &ss.plugins, "plugins", func(ctx context.Context, s string) ([]*systemv1.Plugin, error) {
			res, err := a.pluginService(s).ListPlugins(ctx, &systemv1.ListPluginsRequest{})
			return res.GetPlugins(), err
		})
		ids, labels := []string{""}, []string{style.T("general.resetOff")}
		for _, p := range plugins.value {
			m := p.GetManifest()
			if slices.Contains(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_PASSWORD_RESET) {
				ids, labels = append(ids, m.GetId()), append(labels, cmpOr(m.GetName(), m.GetId()))
			}
		}
		detail := style.T("general.resetPluginDetail")
		if len(ids) == 1 {
			detail = style.T("general.resetPluginNone")
		}
		if !slices.Contains(ids, d.resetPlugin) {
			ids, labels = append(ids, d.resetPlugin), append(labels, d.resetPlugin)
		}
		g.row(style.T("general.resetPlugin"), detail, nil, func() {
			i := slices.Index(ids, d.resetPlugin)
			choose(style.T("general.resetPlugin"), &i, labels, func(i int) {
				d.resetPlugin = ids[i]
			})
		})
	})
	group("network", style.T("general.network"), style.T("general.networkFooter"), func(g *settingsGroup) {
		text(&d.baseURL, style.T("general.baseUrl"), style.T("general.baseUrlDetail"), "/mavio")(g)
		detail := style.T("general.httpsPortDetail")
		if mavioDev {
			detail = style.T("general.httpsPortMavioDev")
		}
		g.row(style.T("general.httpsPort"), detail, nil, func() {
			ui.NumberInput(bindFloat(&d.httpsPort), 0, 65535, 1).Label(style.T("general.httpsPort"))
		})
		if d.httpsPort > 0 {
			text(&d.certificate, style.T("general.certificate"), style.T("general.certificateDetail"), "/etc/mavio/cert.pem")(g)
			text(&d.key, style.T("general.key"), "", "/etc/mavio/key.pem")(g)
		}
		g.switchRow(style.T("general.discovery"), style.T("general.discoveryDetail"), &d.discovery)
		if mavioDev {
			g.switchRow(style.T("general.relay"), style.T("general.relayDetail"), &d.relay)
		}
	})
	changed := *d != f.saved
	a.saveRow(changed, func() { f.draft = f.saved }, f.notice, f.err, func() {
		draft := *d
		f.err = nil
		settings := systemv1.GeneralSettings_builder{
			Network: systemv1.NetworkSettings_builder{
				ServerName: new(strings.TrimSpace(draft.name)), BaseUrl: new(strings.TrimSpace(draft.baseURL)), HttpsPort: new(int32(draft.httpsPort)),
				CertificatePath: new(strings.TrimSpace(draft.certificate)), KeyPath: new(strings.TrimSpace(draft.key)),
				LocalDiscovery: new(draft.discovery), Relay: new(draft.relay),
			}.Build(),
			Metadata:            systemv1.MetadataSettings_builder{PreferredLanguage: new(draft.language), Country: new(draft.country)}.Build(),
			SessionIdleDays:     new(int32(draft.idleDays)),
			PasswordResetPlugin: new(draft.resetPlugin),
		}.Build()
		a.saveSettings(func(ctx context.Context, server string) error {
			_, err := a.systemService(server).UpdateGeneralSettings(ctx, systemv1.UpdateGeneralSettingsRequest_builder{Settings: settings}.Build())
			return err
		}, func(err error) {
			f.err = err
			if err == nil {
				f.saved, f.notice = draft, "general.saved"
			}
		})
	})
}

// accelerationTitles name the hardware accelerations.
var accelerationTitles = map[playbackv1.HardwareAcceleration]string{
	playbackv1.HardwareAcceleration_HARDWARE_ACCELERATION_AUTO:         "transcoding.accelerationAuto",
	playbackv1.HardwareAcceleration_HARDWARE_ACCELERATION_NONE:         "transcoding.accelerationNone",
	playbackv1.HardwareAcceleration_HARDWARE_ACCELERATION_VIDEOTOOLBOX: "VideoToolbox",
}

var (
	encoderPresets = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
	tonemaps       = []string{"bt2390", "hable", "mobius", "reinhard", "clip", "linear", "gamma"}
	tonemapRanges  = []string{"auto", "tv", "pc"}
	deinterlacers  = []string{"yadif", "bwdif"}
)

func transcodingDraftOf(t *playbackv1.TranscodingSettings) transcodingDraft {
	return transcodingDraft{
		acceleration: t.GetHardwareAcceleration(), hardwareEncoding: t.GetHardwareEncoding(), preset: t.GetEncoderPreset(),
		avcCRF: float64(t.GetH264Crf()), hevcCRF: float64(t.GetH265Crf()), threads: float64(t.GetThreads()),
		tonemap: t.GetTonemapAlgorithm(), tonemapRange: t.GetTonemapRange(), tonemapDesat: t.GetTonemapDesat(), tonemapPeak: t.GetTonemapPeak(),
		deinterlace: t.GetDeinterlaceMethod(), doubleRate: t.GetDeinterlaceDoubleRate(), crop: t.GetCropBlackBorders(),
		downmixBoost: t.GetDownmixBoost(), folder: t.GetTranscodeDir(),
	}
}

// settings returns the TranscodingSettings of a draft.
func (d transcodingDraft) settings() *playbackv1.TranscodingSettings {
	return playbackv1.TranscodingSettings_builder{
		HardwareAcceleration: new(d.acceleration), HardwareEncoding: new(d.hardwareEncoding), EncoderPreset: new(d.preset),
		H264Crf: new(int32(d.avcCRF)), H265Crf: new(int32(d.hevcCRF)), Threads: new(int32(d.threads)),
		TonemapAlgorithm: new(d.tonemap), TonemapRange: new(d.tonemapRange), TonemapDesat: new(d.tonemapDesat), TonemapPeak: new(d.tonemapPeak),
		DeinterlaceMethod: new(d.deinterlace), DeinterlaceDoubleRate: new(d.doubleRate), CropBlackBorders: new(d.crop),
		DownmixBoost: new(d.downmixBoost), TranscodeDir: new(strings.TrimSpace(d.folder)),
	}.Build()
}

// chooseString builds a choice among values, with labels of their own
// or the values themselves; a value not offered is added.
func chooseString(label string, value *string, values, labels []string, onChange ...func(string)) {
	values, labels = slices.Clone(values), slices.Clone(labels)
	if labels == nil {
		labels = slices.Clone(values)
	}
	if !slices.Contains(values, *value) {
		values, labels = append(values, *value), append(labels, *value)
	}
	i := slices.Index(values, *value)
	choose(label, &i, labels, func(i int) {
		*value = values[i]
		if len(onChange) > 0 && onChange[0] != nil {
			onChange[0](values[i])
		}
	})
}

// transcodingSection builds how the server re-encodes what devices
// cannot play.
func (a *App) transcodingSection() {
	ss := &a.settingsState.admin.server
	f := &ss.transcoding
	sectionHeader(style.T("settings.transcoding"), style.T("transcoding.message"))
	t := a.transcodingSettings()
	if taskStatus(t, func() { ss.transcode.key = "" }, nil) {
		return
	}
	if s := t.value.GetSettings(); s != f.from && (f.from == nil || f.draft == f.saved) {
		f.from, f.draft, f.saved = s, transcodingDraftOf(s), transcodingDraftOf(s)
	}
	d := &f.draft
	number := func(g *settingsGroup, value *float64, label, detail string, lo, hi, step float64) {
		g.row(label, detail, nil, func() {
			ui.NumberInput(bindFloat(value), lo, hi, step).Label(label)
		})
	}
	group("hardware", style.T("transcoding.hardware"), "", func(g *settingsGroup) {
		g.row(style.T("transcoding.acceleration"), style.T("transcoding.accelerationDetail"), nil, func() {
			offered := slices.Clone(t.value.GetAvailableHardwareAccelerations())
			if len(offered) == 0 {
				offered = []playbackv1.HardwareAcceleration{playbackv1.HardwareAcceleration_HARDWARE_ACCELERATION_AUTO, playbackv1.HardwareAcceleration_HARDWARE_ACCELERATION_NONE}
			}
			if !slices.Contains(offered, d.acceleration) && d.acceleration != playbackv1.HardwareAcceleration_HARDWARE_ACCELERATION_UNSPECIFIED {
				offered = append(offered, d.acceleration)
			}
			labels := make([]string, len(offered))
			for i, x := range offered {
				labels[i] = strconv.Itoa(int(x))
				if title, ok := accelerationTitles[x]; ok {
					labels[i] = title
					if strings.HasPrefix(title, "transcoding.") {
						labels[i] = style.T(title)
					}
				}
			}
			i := slices.Index(offered, d.acceleration)
			choose(style.T("transcoding.acceleration"), &i, labels, func(i int) {
				d.acceleration = offered[i]
			})
		})
		if d.acceleration != playbackv1.HardwareAcceleration_HARDWARE_ACCELERATION_NONE {
			g.switchRow(style.T("transcoding.hardwareEncoding"), style.T("transcoding.hardwareEncodingDetail"), &d.hardwareEncoding)
		}
	})
	group("encoding", style.T("transcoding.encoding"), "", func(g *settingsGroup) {
		g.row(style.T("transcoding.preset"), style.T("transcoding.presetDetail"), nil, func() {
			chooseString(style.T("transcoding.preset"), &d.preset, append([]string{""}, encoderPresets...),
				append([]string{style.T("transcoding.presetAuto")}, encoderPresets...))
		})
		number(g, &d.avcCRF, style.T("transcoding.avcCrf"), style.T("transcoding.crfDetail"), 0, 51, 1)
		number(g, &d.hevcCRF, style.T("transcoding.hevcCrf"), "", 0, 51, 1)
		number(g, &d.threads, style.T("transcoding.threads"), style.T("transcoding.threadsDetail"), 0, 256, 1)
	})
	group("video", style.T("transcoding.video"), "", func(g *settingsGroup) {
		g.row(style.T("transcoding.tonemap"), style.T("transcoding.tonemapDetail"), nil, func() {
			chooseString(style.T("transcoding.tonemap"), &d.tonemap, tonemaps, nil)
		})
		g.row(style.T("transcoding.tonemapRange"), "", nil, func() {
			chooseString(style.T("transcoding.tonemapRange"), &d.tonemapRange, tonemapRanges, nil)
		})
		number(g, &d.tonemapDesat, style.T("transcoding.tonemapDesat"), "", 0, 10, 0.1)
		number(g, &d.tonemapPeak, style.T("transcoding.tonemapPeak"), style.T("transcoding.tonemapPeakDetail"), 0, 10000, 1)
		g.row(style.T("transcoding.deinterlace"), "", nil, func() {
			chooseString(style.T("transcoding.deinterlace"), &d.deinterlace, deinterlacers, nil)
		})
		g.switchRow(style.T("transcoding.doubleRate"), style.T("transcoding.doubleRateDetail"), &d.doubleRate)
		g.switchRow(style.T("transcoding.crop"), style.T("transcoding.cropDetail"), &d.crop)
	})
	group("audio", style.T("transcoding.audio"), "", func(g *settingsGroup) {
		number(g, &d.downmixBoost, style.T("transcoding.downmixBoost"), style.T("transcoding.downmixBoostDetail"), 0.5, 3, 0.1)
	})
	group("folder", style.T("transcoding.folder"), style.T("transcoding.folderFooter"), func(g *settingsGroup) {
		g.row(style.T("transcoding.folder"), "", nil, func() {
			ui.TextInput(bindStringDirty(&d.folder)).Placeholder(style.T("transcoding.folderDefault")).Style(mygostyle.Width(288)).Label(style.T("transcoding.folder"))
		})
	})
	changed := *d != f.saved
	a.saveRow(changed, func() { f.draft = f.saved }, f.notice, f.err, func() {
		draft := *d
		f.err = nil
		a.saveSettings(func(ctx context.Context, server string) error {
			_, err := a.playbackService(server).UpdateTranscodingSettings(ctx, playbackv1.UpdateTranscodingSettingsRequest_builder{Settings: draft.settings()}.Build())
			return err
		}, func(err error) {
			f.err = err
			if err == nil {
				f.saved, f.notice = draft, "transcoding.saved"
			}
		})
	})
}

// apiKeysSection builds the keys integrations call the server's API with:
// making one, whose token shows once, and revoking them.
func (a *App) apiKeysSection() {
	ss := &a.settingsState.admin.server
	f := &ss.apiKeys
	sectionHeader(style.T("settings.apiKeys"), style.T("keys.message"))
	t := adminTask(a, &ss.keys, "api-keys", func(ctx context.Context, s string) ([]*authv1.ApiKey, error) {
		res, err := a.authService(s).ListApiKeys(ctx, &authv1.ListApiKeysRequest{})
		return res.GetApiKeys(), err
	})
	server := a.chosenServer().GetId()
	action := func(fn func(ctx context.Context, s authv1connect.AuthServiceClient) error, done func(err error)) {
		ss.busy = "keys"
		client := a.authService(server)
		go func() {
			err := fn(a.ctx, client)
			a.opts.Update(func() {
				ss.busy = ""
				if err == nil {
					a.settingsState.admin.reload++
				}
				done(err)
			})
		}()
	}
	create := func() {
		name := strings.TrimSpace(f.name)
		var res *authv1.CreateApiKeyResponse
		f.err = nil
		action(func(ctx context.Context, s authv1connect.AuthServiceClient) (err error) {
			res, err = s.CreateApiKey(ctx, authv1.CreateApiKeyRequest_builder{Name: &name}.Build())
			return err
		}, func(err error) {
			f.err = err
			if err == nil {
				f.madeName, f.made, f.copied = cmpOr(res.GetApiKey().GetName(), name), res.GetToken(), false
			}
		})
	}
	if taskStatus(t, func() { ss.keys.key = "" }, nil) {
		return
	}
	names := map[string]string{}
	for _, u := range a.users().value {
		names[u.GetId()] = userName(u)
	}
	keys := slices.Clone(t.value)
	footer := style.T("keys.createFooter")
	if f.err != nil && !f.creating {
		footer = errorMessage(f.err)
	}
	group("keys", style.T("keys.list"), footer, func(g *settingsGroup) {
		for _, k := range keys {
			var parts []string
			if n := names[k.GetUserId()]; n != "" {
				parts = append(parts, style.T("keys.actsAs", "name", n))
			}
			if k.HasCreateTime() {
				parts = append(parts, style.T("keys.created", "when", fromNow(k.GetCreateTime().AsTime())))
			}
			if k.HasLastUseTime() {
				parts = append(parts, style.T("keys.used", "when", fromNow(k.GetLastUseTime().AsTime())))
			} else {
				parts = append(parts, style.T("keys.neverUsed"))
			}
			g.row(k.GetName(), strings.Join(parts, " · "), nil, func() {
				dangerButton(style.T("keys.revoke"), ss.busy != "", func() {
					f.revoking, f.confirming = k, true
				}).Key(k.GetId())
			})
		}
		if len(keys) == 0 {
			g.note(style.T("keys.none"), false)
		}
		g.addRow(style.T("keys.new"), func() {
			f.creating, f.name, f.made, f.err = true, "", "", nil
		})
	})
	if f.creating {
		a.newKeyDialog(ss.busy == "keys", create)
	}
	if f.revoking == nil {
		return
	}
	title := style.T("keys.revokeTitle", "name", f.revoking.GetName())
	ui.AlertDialog(bindBool(&f.confirming), title, style.T("keys.revokeMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("keys.revoke"), OnClick: func() {
			id := f.revoking.GetId()
			f.confirming, f.revoking = false, nil
			f.err = nil
			action(func(ctx context.Context, s authv1connect.AuthServiceClient) error {
				_, err := s.RevokeApiKey(ctx, authv1.RevokeApiKeyRequest_builder{Id: &id}.Build())
				return err
			}, func(err error) { f.err = err })
			a.dirty()
		}},
	)
	if !f.confirming {
		f.revoking = nil
	}
}
