package app

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// Signing in (docs/accounts.md §6, docs/clients.md §4.1), as the web UI
// does: a Mavio account at mavio.dev, in the browser or with a link code
// and its QR code, or a server by its address, which a server in the
// Mavio account mode sends back to the Mavio account's sign-in. A card on
// a sky of stickers; in TV mode, the link code alone.

// ClientID is the desktop app's client ID at mavio.dev.
const ClientID = "dev.mavio.desktop"

// discoverWait is how long discovery listens for servers' answers.
const discoverWait = 1500 * time.Millisecond

// quickConnectPoll is how often a Quick Connect request is polled.
const quickConnectPoll = 3 * time.Second

// signInStep is a step of signing in.
type signInStep int

const (
	// stepMavio offers the Mavio account's sign-ins and connecting to a
	// server.
	stepMavio signInStep = iota
	// stepBrowser waits for the browser to come back from mavio.dev.
	stepBrowser
	// stepLink shows a link code and its QR code.
	stepLink
	// stepAddress asks for a server's address.
	stepAddress
	// stepCredentials asks for a standalone server's user and password.
	stepCredentials
	// stepQuickConnect shows a Quick Connect code.
	stepQuickConnect
	// stepSetUp sends a new server's setup to the browser.
	stepSetUp
)

// signIn is the sign-in's state: its step and the steps before, the
// server connected to, and what waits for another device.
type signIn struct {
	step                    signInStep
	history                 []signInStep
	address, name, password string
	// server is the server connected to; in the Mavio account mode, the
	// Mavio account signs in at its mavio.dev.
	server  *capiv1.ServerInfo
	busy    bool
	err     error
	found   task[[]*capiv1.FoundServer]
	browser *capiv1.AccountSignIn
	link    *capiv1.LinkCode
	linkQR  *ui.SVG
	quick   *capiv1.QuickConnect
	// stop stops waiting for the browser, the link code or Quick Connect.
	stop context.CancelFunc
}

// look is the sizes of the sign-in in a layout, after the web UI's.
type look struct {
	tv                                     bool
	gap, title, subtitle, body, label      float32
	button, buttonRadius, field, fieldText float32
	digitW, digitH, digit, icon, qr        float32
}

var (
	cardLook = look{
		gap: 22, title: 28, subtitle: 14, body: 15, label: 13,
		button: 48, buttonRadius: 12, field: 44, fieldText: 15,
		digitW: 40, digitH: 54, digit: 28, icon: 18, qr: 168,
	}
	tvLook = look{
		tv: true, gap: 32, title: 54, subtitle: 26, body: 26, label: 22,
		button: 84, buttonRadius: 22, field: 84, fieldText: 28,
		digitW: 88, digitH: 110, digit: 56, icon: 30, qr: 260,
	}
)

// goTo goes on to step, which Back leaves.
func (a *App) goTo(step signInStep) {
	s := &a.signIn
	s.history = append(s.history, s.step)
	s.step, s.err = step, nil
}

// back goes back a step, giving up what waits on this one.
func (a *App) back() {
	s := &a.signIn
	a.endPending()
	if len(s.history) == 0 {
		return
	}
	s.step, s.history = s.history[len(s.history)-1], s.history[:len(s.history)-1]
	s.err, s.busy = nil, false
	if s.step == stepAddress || len(s.history) == 0 {
		s.server = nil
	}
}

// endPending stops waiting for the browser, a link code or Quick Connect,
// and tells the core to give them up.
func (a *App) endPending() {
	s := &a.signIn
	if s.stop != nil {
		s.stop()
	}
	var req *capiv1.Request
	switch {
	case s.browser != nil:
		req = capiv1.Request_builder{CancelAccountSignIn: capiv1.CancelAccountSignIn_builder{Request: s.browser.GetRequest()}.Build()}.Build()
	case s.link != nil:
		req = capiv1.Request_builder{CancelLink: capiv1.CancelLink_builder{Request: s.link.GetRequest()}.Build()}.Build()
	case s.quick != nil:
		req = capiv1.Request_builder{CancelQuickConnect: capiv1.CancelQuickConnect_builder{Request: s.quick.GetRequest()}.Build()}.Build()
	}
	if req != nil {
		go func() {
			if _, err := a.opts.Core.Call(a.ctx, req); err != nil {
				slog.DebugContext(a.ctx, "give up signing in", "error", err)
			}
		}()
	}
	s.browser, s.link, s.linkQR, s.quick, s.stop = nil, nil, nil, nil, nil
}

// mavioAPI is the API of the mavio.dev to sign the Mavio account in at:
// that of the server connected to, else the app's.
func (a *App) mavioAPI() string {
	if u := a.signIn.server.GetMavioDevUrl(); u != "" {
		return u
	}
	return a.opts.MavioDev
}

// signedIn shows the servers once a sign-in completed: the Mavio
// account's, or the standalone server's.
func (a *App) signedIn(account *capiv1.Account) {
	a.endPending()
	if account.GetId() != "" {
		a.account = account
	}
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{ListServers: &capiv1.ListServers{}}.Build())
		a.opts.Update(func() {
			if err != nil {
				slog.ErrorContext(a.ctx, "list the servers", "error", err)
			}
			a.signIn = signIn{}
			a.setServers(m.GetServers().GetServers())
			a.replace("/home")
		})
	}()
}

// signInView builds the sign-in, over the whole window.
func (a *App) signInView() {
	c := ui.Current()
	s := &a.signIn
	l := cardLook
	if a.prefs.TV {
		l = tvLook
		if s.step != stepLink {
			a.endPending()
			*s = signIn{step: stepLink}
		}
	}
	ui.Shortcut(0, ui.KeyEscape, func() {
		if len(s.history) > 0 {
			a.back()
			a.dirty()
		}
	})
	colors := style.Colors()
	width, height := windowSize(c)
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Background(style.Color(colors.Background)), mygostyle.Overflow(mygostyle.Clip)).DragWindow().Children(func() {
		stickerSky(width, height)
		if l.tv {
			ui.Image(style.Wordmark).Style(mygostyle.Height(60), mygostyle.AspectRatio(244.0/64), mygostyle.Position(mygostyle.Absolute), mygostyle.Top(90), mygostyle.Left(120))
		}
		bar := max(c.TitleBar().Get().Height, 28) + 8
		ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(bar), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)).Children(func() {
			ui.ScrollView().Style(mygostyle.Grow(1)).Children(func() {
				pad := float32(24)
				if l.tv {
					pad = 90
				}
				ui.Column().Style(mygostyle.MinHeight(height-bar), mygostyle.Padding(pad), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
					maxWidth, padX, padTop, padBottom, radius := float32(460), float32(40), float32(40), float32(34), float32(26)
					if l.tv {
						maxWidth, padX, padTop, padBottom, radius = 1040, 90, 80, 80, 44
					}
					shadowColor := mygostyle.RGBA(0, 0, 0, 0.14)
					if c.Theme().Dark {
						shadowColor = mygostyle.RGBA(0, 0, 0, 0.5)
					}
					card := ui.Column().Style(mygostyle.Width(min(maxWidth, width-2*pad)), mygostyle.Radius(radius), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 30, Blur: 80, Spread: 0, Color: shadowColor})).Material(glass.Blur{Radius: 40})
					card.Children(func() {
						ui.Column().Style(mygostyle.Radius(radius), mygostyle.Background(signInCard()), mygostyle.BorderWidth(1), mygostyle.BorderColor(signInSeparator()), mygostyle.Gap(l.gap), mygostyle.Align(mygostyle.Stretch), mygostyle.Padding(padTop, padX, padBottom)).Children(func() {
							switch s.step {
							case stepBrowser:
								a.browserView(l)
							case stepLink:
								a.linkView(l)
							case stepAddress:
								a.addressView(l)
							case stepCredentials:
								a.credentialsView(l)
							case stepQuickConnect:
								a.quickConnectView(l)
							case stepSetUp:
								a.setUpView(l)
							default:
								a.mavioView(l)
							}
						})
					})
				})
			})
		})
	})
}

func signInCard() mygostyle.Color {
	c := ui.Current()
	if c.Theme().Dark {
		return mygostyle.RGBA(28, 28, 30, 0.82)
	}
	return mygostyle.RGBA(255, 255, 255, 0.84)
}

func signInSeparator() mygostyle.Color {
	c := ui.Current()
	if c.Theme().Dark {
		return mygostyle.RGBA(84, 84, 88, 0.5)
	}
	return mygostyle.RGBA(60, 60, 67, 0.14)
}

func signInField() mygostyle.Color {
	c := ui.Current()
	if c.Theme().Dark {
		return mygostyle.RGBA(118, 118, 128, 0.12)
	}
	return mygostyle.RGBA(255, 255, 255, 0.9)
}

// stickerSky builds the screen behind sign-in, Popcorn parade
// (libs/design/stickers/sky.json): a sky from top to bottom, clouds
// drifting right, stars twinkling in the dark, and stickers bobbing and
// swaying over it; still with reduced motion.
func stickerSky(width, height float32) {
	c := ui.Current()
	dark := c.Theme().Dark
	top, bottom, cloud := design.SkyLightTop, design.SkyLightBottom, design.SkyCloudLight
	if dark {
		top, bottom, cloud = design.SkyDarkTop, design.SkyDarkBottom, design.SkyCloudDark
	}
	sky := ui.LinearGradient{From: mygostyle.Hex(top), To: mygostyle.Hex(bottom), Angle: 180}
	cloudColor, star := mygostyle.Hex(cloud), mygostyle.Hex(design.SkyStarColor)
	stickers := style.SkyStickers()
	ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Width(width), mygostyle.Height(height)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
		t := float64(design.SkyStill)
		if !p.Preferences().ReduceMotion {
			// In float64, seconds since 1970 keep microseconds.
			t = float64(p.Now().UnixNano()) / 1e9
			// Slow drifting looks as smooth at 30 frames a second.
			p.AnimationFrameRate(30)
		}
		p.FillGradient(r, sky, 0)
		w, h := r.W, r.H
		u := min(w, h)
		for _, cl := range design.SkyClouds {
			_, f := math.Modf(float64(cl.X) + t*float64(cl.Speed))
			cx, cy, s := r.X+(float32(f)*1.4-0.2)*w, r.Y+cl.Y*h, cl.Size*u
			// One path, so that where puffs overlap is no denser.
			var path ui.Path
			for _, pf := range design.SkyPuffs {
				path.Circle(cx+pf.DX*s, cy+pf.DY*s, pf.R*s)
			}
			p.FillPath(&path, cloudColor)
		}
		if dark {
			size := design.SkyStarSize * u
			for _, st := range design.SkyStars {
				a := 0.3 + 0.5*float32(math.Abs(math.Sin(t+float64(st.Phase))))
				p.Fill(ui.Rect{X: r.X + st.X*w, Y: r.Y + st.Y*h, W: size, H: size}, star.Alpha(a), 0)
			}
		}
		for i, st := range design.SkyStickers {
			svg := stickers[i]
			if svg == nil {
				continue
			}
			phase := t*float64(st.Speed) + float64(st.Phase)
			s := st.Size * u
			x := r.X + st.X*w
			y := r.Y + st.Y*h + design.SkyBob*u*float32(math.Sin(phase))
			turn := float64(st.Rotation) + design.SkySway*math.Sin(0.8*t*float64(st.Speed)+float64(st.Phase))
			// Placed by the transform rather than the rectangle, which
			// snaps to pixels, so that it glides.
			p.Transform(ui.Rotation(float32(turn*180/math.Pi)).Then(ui.Translation(x, y)).Around(0, 0), func() {
				p.Image(svg, ui.Rect{X: -s / 2, Y: -s / 2, W: s, H: s}, ui.FillBox)
			})
		}
	})
}

// steps builds a step's back link, eyebrow, title and the line under it.
func (a *App) steps(l look, eyebrow, title, subtitle string) {
	colors := style.Colors()
	if len(a.signIn.history) > 0 && !l.tv {
		b := ui.ButtonBase().Style(mygostyle.Gap(2), mygostyle.Align(mygostyle.Center), mygostyle.AlignSelf(mygostyle.Start), mygostyle.Hover(mygostyle.Opacity(0.8))).Label(style.T("action.back"))
		b.Children(func() {
			ui.Icon(style.Icon("back", false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(style.Color(colors.AccentText)))
			ui.Text(style.T("action.back")).Style(mygostyle.FontSize(15), mygostyle.TextColor(style.Color(colors.AccentText)))
		})
		b.OnClick(func() {
			a.back()
			a.dirty()
		})
	}
	if title == "" {
		return
	}
	ui.Column().Style(mygostyle.Gap(6)).Children(func() {
		if eyebrow != "" {
			ui.Text(eyebrow).Style(mygostyle.FontSize(l.label), mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextTertiary)))
		}
		ui.Text(title).Style(mygostyle.FontSize(l.title), mygostyle.FontWeight(700), mygostyle.TextColor(style.Color(colors.TextPrimary)))
		if subtitle != "" {
			ui.Text(subtitle).Style(mygostyle.FontSize(l.subtitle), mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.SingleLine(true))
		}
	})
}

func body(l look, text string) ui.Element {
	return ui.Text(text).Style(mygostyle.FontSize(l.body), mygostyle.TextColor(style.Color(style.Colors().TextSecondary)))
}

// action builds a button of sign-in, as wide as its step.
func action(l look, primary bool, icon, label string) ui.Element {
	colors := style.Colors()
	fill, text := colors.Fill, colors.TextPrimary
	hoverAttr := mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected)))
	if primary {
		fill, text = colors.Button, colors.OnButton
		hoverAttr = mygostyle.Hover(mygostyle.Opacity(0.9))
	}
	b := ui.ButtonBase().Key(label).Style(
		mygostyle.MinHeight(l.button), mygostyle.Padding(0, 20), mygostyle.Gap(8),
		mygostyle.Radius(l.buttonRadius), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center),
		mygostyle.Background(style.Color(fill)),
		hoverAttr,
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
		mygostyle.Disabled(mygostyle.Opacity(0.5)),
	).Label(label)
	b.Children(func() {
		if icon != "" {
			ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(l.icon), mygostyle.Height(l.icon), mygostyle.TextColor(style.Color(text)))
		}
		ui.Text(label).Style(mygostyle.FontSize(l.body+1), mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(text)), mygostyle.SingleLine(true))
	})
	return b
}

// or builds a line between ways of going on, broken by "or".
func or() {
	colors := style.Colors()
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Box().Style(mygostyle.Height(1), mygostyle.Grow(1), mygostyle.Background(signInSeparator()))
		ui.Text(style.T("auth.or")).Style(mygostyle.FontSize(13), mygostyle.TextColor(style.Color(colors.TextTertiary)))
		ui.Box().Style(mygostyle.Height(1), mygostyle.Grow(1), mygostyle.Background(signInSeparator()))
	})
}

func field(l look, label string, value *ui.Signal[string], placeholder string, password, focus bool, onSubmit func()) {
	colors := style.Colors()
	ui.Column().Key(label).Style(mygostyle.Gap(8)).Children(func() {
		ui.Text(label).Style(mygostyle.FontSize(l.label), mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextSecondary)))
		ti := ui.TextInput(value)
		if placeholder != "" {
			ti.Placeholder(placeholder)
		}
		if password {
			ti.Password(true)
		}
		if onSubmit != nil {
			ti.OnSubmit(onSubmit)
		}
		el := ti.Style(mygostyle.Height(l.field), mygostyle.FontSize(l.fieldText), mygostyle.Padding(0, 14), mygostyle.Radius(10), mygostyle.Background(signInField()), mygostyle.BorderWidth(1), mygostyle.BorderColor(signInSeparator())).Label(label)
		if focus {
			el.AutoFocus()
		}
	})
}

func errorLine(err error) {
	if err != nil {
		ui.Text(errorMessage(err)).Style(mygostyle.FontSize(15), mygostyle.TextColor(style.Color(style.Colors().Danger)))
	}
}

func waiting(l look) {
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
		activityIndicator(28, time.Time{})
		body(l, style.T("auth.waiting"))
	})
}

// codeBoxes shows a code to enter on another device, a character to a
// box.
func codeBoxes(l look, code string) {
	colors := style.Colors()
	ui.Row().Style(mygostyle.Gap(l.gap/3.5), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Label(code).Children(func() {
		for i, r := range code {
			if r == '-' {
				ui.Text("–").Key(i).Style(mygostyle.Width(12), mygostyle.TextAlign(mygostyle.Center), mygostyle.TextColor(style.Color(colors.TextTertiary)))
				continue
			}
			ui.Box().Key(i).Style(mygostyle.Width(l.digitW), mygostyle.Height(l.digitH), mygostyle.Radius(l.buttonRadius), mygostyle.Background(style.Color(colors.Fill)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
				ui.Text(string(r)).Style(mygostyle.Font("monospace"), mygostyle.FontSize(l.digit), mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextPrimary)))
			})
		}
	})
}

// mavioView offers signing a Mavio account in, in the browser or with a
// link code, and connecting to a server by its address.
func (a *App) mavioView(l look) {
	s := &a.signIn
	colors := style.Colors()
	if len(s.history) > 0 {
		a.steps(l, "", "", "")
	}
	ui.Column().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Image(style.Wordmark).Style(mygostyle.Height(36), mygostyle.Margin(0, 0, 12))
		ui.Text(style.T("auth.welcome")).Style(mygostyle.FontSize(l.title), mygostyle.FontWeight(700), mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.TextAlign(mygostyle.Center))
		if s.server != nil {
			ui.Text(s.server.GetName()).Style(mygostyle.FontSize(l.subtitle), mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.SingleLine(true))
		}
	})
	errorLine(s.err)
	action(l, true, "", style.T("auth.signInWithMavio")).Disabled(s.busy).OnClick(func() {
		if !s.busy {
			a.startBrowserSignIn()
			a.dirty()
		}
	})
	action(l, false, "devices", style.T("auth.useLinkCode")).Disabled(s.busy).OnClick(func() {
		if !s.busy {
			a.goTo(stepLink)
			a.dirty()
		}
	})
	if s.server == nil {
		or()
		action(l, false, "server", style.T("auth.connectToServer")).OnClick(func() {
			a.goTo(stepAddress)
			a.dirty()
		})
	}
}

// startBrowserSignIn opens mavio.dev's sign-in in the browser and waits
// for it to come back.
func (a *App) startBrowserSignIn() {
	s := &a.signIn
	s.busy, s.err = true, nil
	api := a.mavioAPI()
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{
			StartAccountSignIn: capiv1.StartAccountSignIn_builder{Api: api, ClientId: ClientID}.Build(),
		}.Build())
		a.opts.Update(func() {
			s.busy = false
			if err != nil {
				s.err = err
				return
			}
			b := m.GetAccountSignIn()
			ctx, cancel := context.WithCancel(a.ctx)
			a.goTo(stepBrowser)
			s.browser, s.stop = b, cancel
			a.openURL(b.GetUrl())
			go a.waitForBrowser(ctx, b.GetRequest())
		})
	}()
}

func (a *App) waitForBrowser(ctx context.Context, request uint64) {
	m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{
		FinishAccountSignIn: capiv1.FinishAccountSignIn_builder{Request: request}.Build(),
	}.Build())
	if ctx.Err() != nil {
		return
	}
	a.opts.Update(func() {
		s := &a.signIn
		if s.browser.GetRequest() != request {
			return
		}
		s.browser, s.stop = nil, nil
		if err != nil {
			a.back()
			// Declined at mavio.dev, signing in starts over, as cancelled.
			if e := coreError(err); e == nil || e.Code != capiv1.Error_CODE_NOT_FOUND {
				s.err = err
			}
			return
		}
		a.signedIn(m.GetAccount())
	})
}

func (a *App) openURL(u string) {
	if a.opts.OpenURL == nil {
		return
	}
	if err := a.opts.OpenURL(u); err != nil {
		slog.ErrorContext(a.ctx, "open the browser", "url", u, "error", err)
		a.signIn.err = err
	}
}

// browserView waits for the browser to come back from mavio.dev.
func (a *App) browserView(l look) {
	s := &a.signIn
	host := hostOf(s.browser.GetUrl())
	a.steps(l, "", style.T("auth.continueInBrowser"), "")
	body(l, style.T("auth.continueInBrowserMessage", "host", host))
	errorLine(s.err)
	waiting(l)
	action(l, false, "external", style.T("auth.openBrowserAgain")).OnClick(func() {
		if s.browser != nil {
			a.openURL(s.browser.GetUrl())
			a.dirty()
		}
	})
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	return p.Host
}

// startLink asks mavio.dev for a link code and polls it until it is
// approved, asking for another as it expires.
func (a *App) startLink() {
	s := &a.signIn
	s.busy, s.err = true, nil
	api := a.mavioAPI()
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{
			StartLink: capiv1.StartLink_builder{Api: api, ClientId: ClientID}.Build(),
		}.Build())
		a.opts.Update(func() {
			s.busy = false
			if s.step != stepLink {
				return
			}
			if err != nil {
				s.err = err
				return
			}
			link := m.GetLinkCode()
			ctx, cancel := context.WithCancel(a.ctx)
			s.link, s.linkQR, s.stop = link, qrCode(link.GetVerificationUriComplete()), cancel
			go a.pollLink(ctx, link)
		})
	}()
}

func (a *App) pollLink(ctx context.Context, link *capiv1.LinkCode) {
	t := time.NewTicker(max(time.Duration(link.GetIntervalMs())*time.Millisecond, time.Second))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if time.Now().UnixMilli() > link.GetExpiresMs() {
			a.opts.Update(func() {
				if a.signIn.link == link {
					a.endPending()
					a.startLink()
				}
			})
			return
		}
		m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{PollLink: capiv1.PollLink_builder{Request: link.GetRequest()}.Build()}.Build())
		if ctx.Err() != nil {
			return
		}
		switch {
		case err != nil:
			a.opts.Update(func() {
				if a.signIn.link == link {
					a.signIn.link, a.signIn.stop, a.signIn.err = nil, nil, err
				}
			})
			return
		case m.HasAccount():
			a.opts.Update(func() {
				if a.signIn.link == link {
					a.signIn.link, a.signIn.stop = nil, nil
					a.signedIn(m.GetAccount())
				}
			})
			return
		}
	}
}

// qrCode is the QR code of text, black on a transparent ground.
func qrCode(text string) *ui.SVG {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d"><path fill="#000" d="`, code.Size, code.Size)
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	svg, err := ui.ParseSVG([]byte(b.String()))
	if err != nil {
		return nil
	}
	return svg
}

// linkView shows the link code to approve at mavio.dev/link, and its QR
// code, which opens the page with the code filled in.
func (a *App) linkView(l look) {
	s := &a.signIn
	colors := style.Colors()
	if s.link == nil && !s.busy && s.err == nil {
		a.startLink()
	}
	a.steps(l, "", style.T("auth.signInWithMavio"), s.server.GetName())
	if link := s.link; link != nil {
		where := strings.TrimPrefix(strings.TrimPrefix(link.GetVerificationUri(), "https://"), "http://")
		body(l, style.T("auth.linkMessage", "url", where))
		codeBoxes(l, link.GetUserCode())
		if s.linkQR != nil {
			ui.Column().Style(mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Box().Style(mygostyle.Padding(l.qr/14), mygostyle.Radius(l.buttonRadius), mygostyle.Background(mygostyle.RGB(255, 255, 255))).Children(func() {
					ui.Image(s.linkQR).Style(mygostyle.Width(l.qr), mygostyle.Height(l.qr)).Label(link.GetVerificationUriComplete())
				})
				ui.Text(style.T("auth.scanLinkCode")).Style(mygostyle.FontSize(l.subtitle), mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.TextAlign(mygostyle.Center))
			})
		}
	}
	if s.err != nil {
		errorLine(s.err)
		action(l, false, "", style.T("auth.tryAgain")).OnClick(func() {
			s.err = nil
			a.dirty()
		})
		return
	}
	waiting(l)
}

// addressView asks for a server's address, offering those on the
// network.
func (a *App) addressView(l look) {
	s := &a.signIn
	colors := style.Colors()
	a.steps(l, "", style.T("auth.connectToServer"), "")
	body(l, style.T("auth.serverAddressMessage"))
	addrSig := bindString(&s.address)
	submit := func() {
		if !s.busy && strings.TrimSpace(s.address) != "" {
			a.probe(strings.TrimSpace(s.address))
			a.dirty()
		}
	}
	field(l, style.T("auth.server"), addrSig, "http://192.168.1.5:8686", false, true, submit)
	errorLine(s.err)
	action(l, true, "", style.T("action.continue")).Disabled(func() bool {
		return s.busy || strings.TrimSpace(addrSig.Get()) == ""
	}).OnClick(submit)
	found := load(a, &s.found, "discover", func(ctx context.Context) ([]*capiv1.FoundServer, error) {
		m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{Discover: capiv1.Discover_builder{WaitMs: uint32(discoverWait.Milliseconds())}.Build()}.Build())
		return m.GetFoundServers().GetServers(), err
	})
	if len(found.value) == 0 {
		return
	}
	ui.Column().Style(mygostyle.Gap(8)).Children(func() {
		ui.Text(style.T("auth.nearby")).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextTertiary)))
		ui.Column().Style(mygostyle.Radius(12), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(signInField())).Children(func() {
			for i, f := range found.value {
				if i > 0 {
					ui.Box().Key(i).Style(mygostyle.Height(1), mygostyle.Margin(0, 0, 0, 48), mygostyle.Background(signInSeparator()))
				}
				row := ui.ButtonBase().Key(f.GetId()).Style(mygostyle.Padding(10, 14), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected)))).Label(f.GetName())
				row.Children(func() {
					ui.Icon(style.Icon("server", false)).Style(mygostyle.Width(22), mygostyle.Height(22), mygostyle.TextColor(style.Color(colors.Accent)))
					ui.Column().Style(mygostyle.Grow(1)).Children(func() {
						ui.Text(f.GetName()).Style(mygostyle.FontSize(15), mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
						ui.Text(f.GetAddress()).Style(mygostyle.FontSize(13), mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
					})
				})
				row.OnClick(func() {
					if !s.busy {
						s.address = f.GetAddress()
						a.probe(f.GetAddress())
						a.dirty()
					}
				})
			}
		})
	})
}

// probe asks the server at address who it is, and goes on to the way it
// signs people in: the Mavio account's sign-in at its mavio.dev, its
// setup in the browser, or its users' credentials.
func (a *App) probe(address string) {
	s := &a.signIn
	s.busy, s.err = true, nil
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{Probe: capiv1.Probe_builder{Address: address}.Build()}.Build())
		a.opts.Update(func() {
			s.busy = false
			if s.step != stepAddress {
				return
			}
			if err != nil {
				s.err = err
				return
			}
			info := m.GetServerInfo()
			s.server, s.address = info, info.GetAddress()
			switch {
			case info.GetMode() == capiv1.AccountMode_ACCOUNT_MODE_MAVIO_DEV:
				a.goTo(stepMavio)
			case info.GetSetupRequired():
				a.goTo(stepSetUp)
			default:
				a.goTo(stepCredentials)
			}
		})
	}()
}

// setUpView sends a server not set up yet to the browser, where its setup
// chooses its mode.
func (a *App) setUpView(l look) {
	s := &a.signIn
	colors := style.Colors()
	a.steps(l, style.T("auth.newServerSetup"), style.T("auth.setUpElsewhere", "server", s.server.GetName()), "")
	body(l, style.T("auth.setUpElsewhereMessage"))
	ui.Text(s.server.GetAddress()).Style(mygostyle.Font("monospace"), mygostyle.FontSize(l.title-6), mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
	action(l, true, "external", style.T("auth.openInBrowser")).OnClick(func() {
		a.openURL(s.server.GetAddress())
		a.dirty()
	})
}

// credentialsView asks for the name and password of a user of a
// standalone server, or offers Quick Connect.
func (a *App) credentialsView(l look) {
	s := &a.signIn
	subtitle := style.T("auth.standaloneServer") + " · " + s.server.GetAddress()
	a.steps(l, "", style.T("auth.signInTo", "server", s.server.GetName()), subtitle)
	nameSig := bindString(&s.name)
	pwSig := bindString(&s.password)
	submit := func() {
		if strings.TrimSpace(s.name) != "" && !s.busy {
			a.submitCredentials()
			a.dirty()
		}
	}
	field(l, style.T("auth.username"), nameSig, "", false, true, nil)
	field(l, style.T("auth.password"), pwSig, "", true, false, submit)
	errorLine(s.err)
	action(l, true, "", style.T("auth.signIn")).Disabled(func() bool {
		return strings.TrimSpace(nameSig.Get()) == "" || s.busy
	}).OnClick(submit)
	or()
	action(l, false, "devices", style.T("auth.quickConnect")).Disabled(s.busy).OnClick(func() {
		if !s.busy {
			a.startQuickConnect()
			a.dirty()
		}
	})
}

func (a *App) submitCredentials() {
	s := &a.signIn
	s.busy, s.err = true, nil
	address, name, password := s.address, strings.TrimSpace(s.name), s.password
	go func() {
		_, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{
			SignIn: capiv1.SignIn_builder{Address: address, Name: name, Password: password}.Build(),
		}.Build())
		a.opts.Update(func() {
			s.busy = false
			if err != nil {
				s.err = err
				return
			}
			a.signedIn(nil)
		})
	}()
}

// startQuickConnect asks the server for a Quick Connect code and polls
// the request until it is authorized.
func (a *App) startQuickConnect() {
	s := &a.signIn
	s.busy, s.err = true, nil
	address := s.address
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{StartQuickConnect: capiv1.StartQuickConnect_builder{Address: address}.Build()}.Build())
		a.opts.Update(func() {
			s.busy = false
			if err != nil {
				s.err = err
				return
			}
			q := m.GetQuickConnect()
			ctx, cancel := context.WithCancel(a.ctx)
			a.goTo(stepQuickConnect)
			s.quick, s.stop = q, cancel
			go a.pollQuickConnect(ctx, q.GetRequest())
		})
	}()
}

func (a *App) pollQuickConnect(ctx context.Context, request uint64) {
	t := time.NewTicker(quickConnectPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{PollQuickConnect: capiv1.PollQuickConnect_builder{Request: request}.Build()}.Build())
		if ctx.Err() != nil {
			return
		}
		switch {
		case err != nil:
			a.opts.Update(func() {
				if a.signIn.quick.GetRequest() == request {
					a.signIn.quick, a.signIn.stop, a.signIn.err = nil, nil, err
				}
			})
			return
		case m.HasServer():
			a.opts.Update(func() {
				if a.signIn.quick.GetRequest() == request {
					a.signIn.quick, a.signIn.stop = nil, nil
					a.signedIn(nil)
				}
			})
			return
		}
	}
}

// quickConnectView shows the Quick Connect code while waiting for it to be
// entered.
func (a *App) quickConnectView(l look) {
	s := &a.signIn
	a.steps(l, "", style.T("auth.quickConnectTitle"), s.server.GetName())
	if q := s.quick; q != nil {
		body(l, style.T("auth.quickConnectCode", "code", q.GetCode()))
		codeBoxes(l, q.GetCode())
	}
	if s.err != nil {
		errorLine(s.err)
		action(l, false, "", style.T("auth.tryAgain")).OnClick(func() {
			a.back()
			a.startQuickConnect()
			a.dirty()
		})
		return
	}
	waiting(l)
}
