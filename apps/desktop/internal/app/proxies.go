package app

import (
	"context"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"

	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// systemProxyID is the ID that chooses the system proxy.
const systemProxyID = "system"

// proxiesState is the state of the settings' Proxies: the proxy edited,
// and the tests of each proxy, by its ID ("" for the one edited).
type proxiesState struct {
	list    task[[]*systemv1.Proxy]
	editing *string // the ID of the proxy edited, "" for a new one
	draft   proxyDraft
	tests   map[string]proxyTest
	busy    string
	err     error
	// confirming asks before deleting the proxy edited, and closing before
	// its dialog closes with its changes.
	confirming bool
	closing    closeGuard
	choosing   map[string]string // the server's requests' proxies being saved
	chooseErr  error             // of saving one
}

// proxyTest is a test of a proxy, running or done.
type proxyTest struct {
	running bool
	res     *systemv1.TestProxyResponse
	err     error
}

// proxyDraft is what a proxy's form holds.
type proxyDraft struct {
	name, kind, host, username, password string
	port                                 float64
	clearPassword                        bool
}

// proxyKinds are the kinds of proxies, by the scheme of their addresses.
var proxyKinds = []struct {
	value string
	kind  systemv1.ProxyKind
	label string
}{
	{"http", systemv1.ProxyKind_PROXY_KIND_HTTP, "HTTP"},
	{"socks4", systemv1.ProxyKind_PROXY_KIND_SOCKS4, "SOCKS4"},
	{"socks5", systemv1.ProxyKind_PROXY_KIND_SOCKS5, "SOCKS5"},
}

// proxyAddress returns a proxy's address, kind://host:port.
func proxyAddress(p *systemv1.Proxy) string {
	scheme := ""
	for _, k := range proxyKinds {
		if k.kind == p.GetKind() {
			scheme = k.value
		}
	}
	return scheme + "://" + net.JoinHostPort(p.GetHost(), strconv.Itoa(int(p.GetPort())))
}

func (a *App) proxyService(id string) systemv1connect.ProxyServiceClient {
	return systemv1connect.NewProxyServiceClient(a.connectHTTP(), serverURL(id))
}

// proxies loads the proxies of the server chosen: the system proxy, then
// the others by name.
func (a *App) proxies() *task[[]*systemv1.Proxy] {
	ps := &a.settingsState.admin.proxies
	return adminTask(a, &ps.list, "proxies", func(ctx context.Context, s string) ([]*systemv1.Proxy, error) {
		res, err := a.proxyService(s).ListProxies(ctx, &systemv1.ListProxiesRequest{})
		return res.GetProxies(), err
	})
}

// proxyChoices returns the choices of a proxy: none, the system proxy,
// then the server's by name; one chosen but gone by its ID.
func proxyChoices(list []*systemv1.Proxy, current string) (ids, labels []string) {
	ids, labels = []string{"", systemProxyID}, []string{style.T("proxies.none"), style.T("proxies.system")}
	own := slices.DeleteFunc(slices.Clone(list), func(p *systemv1.Proxy) bool { return p.GetSystem() })
	slices.SortFunc(own, func(x, y *systemv1.Proxy) int {
		return strings.Compare(strings.ToLower(x.GetName()), strings.ToLower(y.GetName()))
	})
	for _, p := range own {
		ids, labels = append(ids, p.GetId()), append(labels, p.GetName())
	}
	if !slices.Contains(ids, current) {
		ids, labels = append(ids, current), append(labels, style.T("proxies.unknown"))
	}
	return ids, labels
}

func (a *App) proxiesSection() {
	ps := &a.settingsState.admin.proxies
	sectionHeader(style.T("settings.proxies"), style.T("proxies.message"))
	t := a.proxies()
	if taskStatus(t, func() { ps.list.key = "" }, nil) {
		return
	}
	var system *systemv1.Proxy
	var own []*systemv1.Proxy
	for _, p := range t.value {
		if p.GetSystem() {
			system = p
		} else {
			own = append(own, p)
		}
	}
	if system != nil {
		group("system", "", style.T("proxies.systemFooter"), func(g *settingsGroup) {
			color, detail := mygostyle.RGB(0x8E, 0x8E, 0x93), style.T("proxies.systemUnset")
			if system.GetKind() != systemv1.ProxyKind_PROXY_KIND_UNSPECIFIED {
				color, detail = mygostyle.RGB(0x00, 0x7A, 0xFF), proxyAddress(system)
				if len(system.GetBypass()) > 0 {
					detail += " · " + style.T("proxies.bypass", "hosts", strings.Join(system.GetBypass(), ", "))
				}
			}
			a.proxyLine(g, system, color, style.T("proxies.system"), detail, false)
		})
	}
	var edited *systemv1.Proxy
	group("proxies", style.T("proxies.list"), "", func(g *settingsGroup) {
		for _, p := range own {
			if ps.editing != nil && *ps.editing == p.GetId() {
				edited = p
			}
			detail := proxyAddress(p)
			if p.GetUsername() != "" {
				detail += " · " + p.GetUsername()
			}
			a.proxyLine(g, p, mygostyle.RGB(0x30, 0xB0, 0xC7), p.GetName(), detail, true, func() {
				a.editProxy(p)
				a.dirty()
			})
		}
		if len(own) == 0 {
			g.note(style.T("proxies.empty"), false)
		}
		g.addRow(style.T("proxies.add"), func() {
			a.editProxy(nil)
		})
	})
	a.serverRequests(t.value)
	if ps.editing != nil && (*ps.editing == "" || edited != nil) {
		a.proxyDialog(edited)
	} else {
		ps.closing = closeGuard{}
	}
}

// editProxy opens the form of a proxy, or of a new one when p is nil.
func (a *App) editProxy(p *systemv1.Proxy) {
	ps := &a.settingsState.admin.proxies
	id := p.GetId()
	ps.editing, ps.err = &id, nil
	delete(ps.tests, "")
	ps.draft = proxyDraft{name: p.GetName(), kind: "http", host: p.GetHost(), port: 8080, username: p.GetUsername()}
	if p != nil {
		ps.draft.port = float64(p.GetPort())
		for _, k := range proxyKinds {
			if k.kind == p.GetKind() {
				ps.draft.kind = k.value
			}
		}
	}
}

// proxyLine adds a proxy's line to g: its tile, name and address, which a
// click edits when editable, and its test with the result under it.
func (a *App) proxyLine(g *settingsGroup, p *systemv1.Proxy, color mygostyle.Color, name, detail string, editable bool, onClick ...func()) {
	ps := &a.settingsState.admin.proxies
	colors := style.Colors()
	g.divider()
	ui.Column().Key(g.rows).Children(func() {
		ui.Row().Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			hovered := ui.NewSignal(false)
			b := ui.ButtonBase().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start)).Label(name).Disabled(!editable)
			if editable {
				b.OnHover(hovered.Set)
			}
			b.Children(func() {
				sectionTile("network", color)
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					nameAttrs := []mygostyle.Attr{mygostyle.TextColor(style.Color(colors.TextPrimary))}
					if editable {
						nameAttrs = append(nameAttrs, hoverStyle(hovered, mygostyle.Underline(true)))
					}
					style.Text(ui.Text(name), style.Type().Body).Style(nameAttrs...)
					style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
				})
			})
			if editable && len(onClick) > 0 && onClick[0] != nil {
				fn := onClick[0]
				b.OnClick(fn)
			}
			id := p.GetId()
			a.proxyTestButton(id, func() *systemv1.TestProxyRequest {
				return systemv1.TestProxyRequest_builder{Id: &id}.Build()
			})
		})
		proxyTestResult(ps.tests[p.GetId()])
	})
}

// proxyTestButton builds the button testing a proxy, whose test is keyed
// key, of the request req makes.
func (a *App) proxyTestButton(key string, req func() *systemv1.TestProxyRequest) {
	ps := &a.settingsState.admin.proxies
	test := ps.tests[key]
	label := style.T("proxies.test")
	if test.running {
		label = "…"
	}
	smallButton(label, test.running, func() {
		if ps.tests == nil {
			ps.tests = map[string]proxyTest{}
		}
		ps.tests[key] = proxyTest{running: true}
		r, client := req(), a.proxyService(a.chosenServer().GetId())
		go func() {
			res, err := client.TestProxy(a.ctx, r)
			a.opts.Update(func() { ps.tests[key] = proxyTest{res: res, err: err} })
		}()
	}).Key("test-" + key)
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// proxyTestResult builds a test's result: how long the site took through
// the proxy, the exit address and its country, or why it failed.
func proxyTestResult(t proxyTest) {
	colors := style.Colors()
	failed := func(err string) {
		style.Text(ui.Text(style.T("proxies.testFailed", "error", err)), style.Type().Footnote).
			Style(mygostyle.TextColor(style.Color(colors.Danger)), mygostyle.Padding(0, 16, 10)).Selectable()
	}
	switch {
	case t.err != nil:
		failed(errorMessage(t.err))
	case t.res == nil:
	case !t.res.GetOk():
		failed(t.res.GetError())
	default:
		parts := []string{style.T("proxies.testOk", "ms", t.res.GetLatency().AsDuration().Milliseconds())}
		if ip := t.res.GetExitIp(); ip != "" {
			parts = append(parts, style.T("proxies.exit", "address", ip))
		}
		if country := t.res.GetCountry(); countryCode.MatchString(country) {
			parts = append(parts, regionName(country))
		} else if country != "" {
			parts = append(parts, country)
		}
		style.Text(ui.Text(strings.Join(parts, " · ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Success)), mygostyle.Padding(0, 16, 10))
	}
}

// proxyDialog builds the dialog adding a proxy, or editing p and deleting
// it, and testing it as it stands.
func (a *App) proxyDialog(p *systemv1.Proxy) {
	ps := &a.settingsState.admin.proxies
	open, title := true, style.T("proxies.newTitle")
	if p != nil {
		title = style.T("proxies.editTitle")
	}
	var foot func()
	formDialog(&open, &ps.closing, title, func() {
		group("fields", "", "", func(g *settingsGroup) { foot = a.proxyForm(g, p) })
		ps.closing.compare(ps.draft)
		proxyTestResult(ps.tests[""])
		if ps.err != nil && !ps.confirming {
			footnote(errorMessage(ps.err), true)
		}
	}, func() { foot() })
	if !open {
		ps.editing, ps.confirming = nil, false
	}
	if open && p != nil {
		server := a.chosenServer().GetId()
		title := style.T("proxies.removeTitle", "name", p.GetName())
		ui.AlertDialog(bindBool(&ps.confirming), title, style.T("proxies.removeMessage"),
			ui.AlertButton{Label: style.T("action.cancel")},
			ui.AlertButton{Label: style.T("proxies.remove"), OnClick: func() {
				id := p.GetId()
				ps.confirming = false
				ps.busy, ps.err = "delete", nil
				client := a.proxyService(server)
				go func() {
					_, err := client.DeleteProxy(a.ctx, systemv1.DeleteProxyRequest_builder{Id: &id}.Build())
					a.opts.Update(func() {
						ps.busy, ps.err = "", err
						if err == nil {
							ps.editing = nil
							a.settingsState.admin.reload++
						}
					})
				}()
				a.dirty()
			}},
		)
	}
}

// proxyForm adds the fields of the proxy p, or of a new one, to g, and
// returns what builds its dialog's foot: Delete, Test, Cancel and Save.
func (a *App) proxyForm(g *settingsGroup, p *systemv1.Proxy) (foot func()) {
	ps := &a.settingsState.admin.proxies
	d := &ps.draft
	server := a.chosenServer().GetId()
	text := func(value *string, label, placeholder string) {
		g.row(label, "", nil, func() {
			ui.TextInput(bindStringDirty(value)).Placeholder(placeholder).Style(mygostyle.Width(288)).Label(label)
		})
	}
	text(&d.name, style.T("proxies.name"), "")
	g.row(style.T("proxies.kind"), "", nil, func() {
		values, labels := make([]string, len(proxyKinds)), make([]string, len(proxyKinds))
		for i, k := range proxyKinds {
			values[i], labels[i] = k.value, k.label
		}
		chooseString(style.T("proxies.kind"), &d.kind, values, labels)
	})
	text(&d.host, style.T("proxies.host"), "proxy.lan")
	g.row(style.T("proxies.port"), "", nil, func() {
		ui.NumberInput(bindFloat(&d.port), 1, 65535, 1).Label(style.T("proxies.port"))
	})
	text(&d.username, style.T("proxies.username"), "")
	g.row(style.T("proxies.password"), "", nil, func() {
		in := ui.TextInput(bindStringDirty(&d.password)).Password(true)
		if p.GetHasPassword() && !d.clearPassword {
			in = in.Placeholder(style.T("proxies.passwordKept"))
		}
		in.Style(mygostyle.Width(288)).Label(style.T("proxies.password"))
	})
	if p.GetHasPassword() && d.password == "" {
		g.switchRow(style.T("proxies.clearPassword"), "", &d.clearPassword)
	}
	message := func() *systemv1.Proxy {
		kind := systemv1.ProxyKind_PROXY_KIND_HTTP
		for _, k := range proxyKinds {
			if k.value == d.kind {
				kind = k.kind
			}
		}
		return systemv1.Proxy_builder{
			Id: new(p.GetId()), Name: new(strings.TrimSpace(d.name)), Kind: &kind, Host: new(strings.TrimSpace(d.host)),
			Port: new(int32(d.port)), Username: new(strings.TrimSpace(d.username)), Password: new(d.password),
		}.Build()
	}
	valid := strings.TrimSpace(d.name) != "" && strings.TrimSpace(d.host) != "" && d.port >= 1 && d.port <= 65535
	action := func(what string, fn func(ctx context.Context, s systemv1connect.ProxyServiceClient) error) {
		ps.busy, ps.err = what, nil
		client := a.proxyService(server)
		go func() {
			err := fn(a.ctx, client)
			a.opts.Update(func() {
				ps.busy, ps.err = "", err
				if err == nil {
					ps.editing = nil
					a.settingsState.admin.reload++
				}
			})
		}()
	}
	return func() {
		if p != nil {
			dangerButton(style.T("proxies.remove"), ps.busy != "", func() {
				ps.confirming = true
			})
			ui.Box().Style(mygostyle.Grow(1))
		}
		if valid {
			a.proxyTestButton("", func() *systemv1.TestProxyRequest {
				return systemv1.TestProxyRequest_builder{Proxy: message()}.Build()
			})
		}
		secondaryButton("", style.T("action.cancel")).OnClick(func() {
			ps.editing = nil
			a.dirty()
		})
		label := style.T("action.save")
		if ps.busy == "save" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!valid || ps.busy != "").OnClick(func() {
			m := message()
			action("save", func(ctx context.Context, s systemv1connect.ProxyServiceClient) error {
				if p == nil {
					_, err := s.CreateProxy(ctx, systemv1.CreateProxyRequest_builder{Proxy: m}.Build())
					return err
				}
				clear := d.clearPassword && d.password == ""
				_, err := s.UpdateProxy(ctx, systemv1.UpdateProxyRequest_builder{Proxy: m, ClearPassword: &clear}.Build())
				return err
			})
			a.dirty()
		})
	}
}

// outboundRequests are what the server's own requests reach, each with
// its proxy; mavio.dev and its certificates only in mavio.dev mode.
var outboundRequests = []struct {
	key, label, detail string
	mavioDev           bool
	get                func(*systemv1.OutboundProxies) string
	set                func(*systemv1.OutboundProxies, string)
}{
	{
		"catalogs", "proxies.forCatalogs", "proxies.forCatalogsDetail", false,
		(*systemv1.OutboundProxies).GetPluginCatalogs, (*systemv1.OutboundProxies).SetPluginCatalogs,
	},
	{
		"images", "proxies.forImages", "proxies.forImagesDetail", false,
		(*systemv1.OutboundProxies).GetImages, (*systemv1.OutboundProxies).SetImages,
	},
	{
		"mavio-dev", "proxies.forMavioDev", "proxies.forMavioDevDetail", true,
		(*systemv1.OutboundProxies).GetMavioDev, (*systemv1.OutboundProxies).SetMavioDev,
	},
	{
		"acme", "proxies.forAcme", "proxies.forAcmeDetail", true,
		(*systemv1.OutboundProxies).GetAcme, (*systemv1.OutboundProxies).SetAcme,
	},
}

// serverRequests builds the proxies of the server's own requests, each
// saved as it is chosen.
func (a *App) serverRequests(list []*systemv1.Proxy) {
	ps := &a.settingsState.admin.proxies
	ss := &a.settingsState.admin.server
	t := adminTask(a, &ss.outbound, "outbound-proxies", func(ctx context.Context, s string) (*systemv1.OutboundProxies, error) {
		res, err := a.proxyService(s).GetOutboundProxies(ctx, &systemv1.GetOutboundProxiesRequest{})
		return res.GetProxies(), err
	})
	if !t.loaded || t.err != nil {
		return
	}
	current := t.value
	footer := style.T("proxies.serverRequestsFooter")
	if ps.chooseErr != nil {
		footer = errorMessage(ps.chooseErr)
	}
	group("requests", style.T("proxies.serverRequests"), footer, func(g *settingsGroup) {
		for _, r := range outboundRequests {
			if r.mavioDev && a.account == nil {
				continue
			}
			value, ok := ps.choosing[r.key]
			if !ok {
				value = r.get(current)
			}
			g.row(style.T(r.label), style.T(r.detail), nil, func() {
				ids, labels := proxyChoices(list, value)
				i := slices.Index(ids, value)
				choose(style.T(r.label), &i, labels, func(i int) {
					if ss.busy != "" {
						return
					}
					id := ids[i]
					if ps.choosing == nil {
						ps.choosing = map[string]string{}
					}
					ps.choosing[r.key] = id
					proxies := proto.CloneOf(current)
					r.set(proxies, id)
					a.saveSettings(func(ctx context.Context, server string) error {
						_, err := a.proxyService(server).UpdateOutboundProxies(ctx, systemv1.UpdateOutboundProxiesRequest_builder{Proxies: proxies}.Build())
						return err
					}, func(err error) {
						delete(ps.choosing, r.key)
						ps.chooseErr = err
					})
				})
			})
		}
	})
}
