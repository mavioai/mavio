package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const (
	defaultQQPtloginBase = "https://ssl.ptlogin2.qq.com"
	defaultQQGraphBase   = "https://graph.qq.com"
	defaultWXOpenBase    = "https://open.weixin.qq.com"
	defaultWXLpBase      = "https://long.open.weixin.qq.com"
	qqBrowserUA          = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
)

type qqCredential struct {
	Cookie       string `json:"cookie"`
	UIN          string `json:"uin,omitempty"`
	MusicKey     string `json:"musickey,omitempty"`
	RefreshKey   string `json:"refresh_key,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	LoginType    string `json:"login_type,omitempty"` // "qq", "wechat", "cookie"
	Nick         string `json:"nick,omitempty"`
	AvatarURL    string `json:"avatar_url,omitempty"`
}

type qqLoginState struct {
	QRSig string `json:"qrsig,omitempty"`
	UUID  string `json:"uuid,omitempty"`
	Last  string `json:"last,omitempty"`
}

func (p *plugin) ptloginBase() string {
	if p.qqLoginEP != "" {
		return p.qqLoginEP
	}
	return defaultQQPtloginBase
}

func (p *plugin) qqGraphBase() string {
	if p.qqGraphEP != "" {
		return p.qqGraphEP
	}
	return defaultQQGraphBase
}

func (p *plugin) wxOpenBase() string {
	if p.wxOpenEP != "" {
		return p.wxOpenEP
	}
	return defaultWXOpenBase
}

func (p *plugin) wxLpBase() string {
	if p.wxLpEP != "" {
		return p.wxLpEP
	}
	return defaultWXLpBase
}

func (p *plugin) resolvedCred(ctx context.Context) qqCredential {
	var cred qqCredential
	if guest.DecodeAccountCredential(ctx, "qq", &cred) && (cred.Cookie != "" || cred.MusicKey != "") {
		return cred
	}
	p.mu.RLock()
	c := p.cfg.Cookie
	p.mu.RUnlock()
	if c != "" {
		return parseQQCookieInput(c)
	}
	return qqCredential{}
}

func qqGTK(s string) int64 {
	var e int64 = 5381
	for i := range len(s) {
		e += (e << 5) + int64(s[i])
	}
	return e & 0x7fffffff
}

func hash33(s string) int64 {
	var e int64
	for i := range len(s) {
		e += (e << 5) + int64(s[i])
	}
	return e & 0x7fffffff
}

var (
	ptuiCBRE   = regexp.MustCompile(`ptuiCB\((.*)\)`)
	wxUUIDRE   = regexp.MustCompile(`/connect/qrcode/([A-Za-z0-9_-]+)`)
	wxErrRE    = regexp.MustCompile(`window\.wx_errcode\s*=\s*(\d+)`)
	wxCodeRE   = regexp.MustCompile(`window\.wx_code\s*=\s*['"]([^'"]*)['"]`)
	qqCodeRE   = regexp.MustCompile(`[?&]code=([A-Za-z0-9_-]+)`)
	qqCookieKV = regexp.MustCompile(`([A-Za-z0-9_]+)=([^;\r\n]+)`)
)

func parsePtuiCB(body string) []string {
	m := ptuiCBRE.FindStringSubmatch(body)
	if len(m) < 2 {
		return nil
	}
	raw := m[1]
	var fields []string
	var cur strings.Builder
	inQuote := false
	for i := range len(raw) {
		ch := raw[i]
		switch {
		case ch == '\'':
			inQuote = !inQuote
		case ch == ',' && !inQuote:
			fields = append(fields, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(ch)
		}
	}
	fields = append(fields, strings.TrimSpace(cur.String()))
	return fields
}

func parseQQCookieInput(raw string) qqCredential {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "Cookie:")
	s = strings.TrimPrefix(s, "cookie:")
	kv := map[string]string{}
	for _, m := range qqCookieKV.FindAllStringSubmatch(s, -1) {
		k, v := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		if v != "" {
			kv[k] = v
		}
	}
	uin := kv["uin"]
	if uin == "" {
		uin = kv["o_cookie"]
	}
	if uin == "" {
		uin = kv["wxuin"]
	}
	uin = strings.TrimLeft(strings.TrimPrefix(uin, "o"), "0")
	key := kv["qm_keyst"]
	if key == "" {
		key = kv["qqmusic_key"]
	}
	if key == "" {
		key = kv["musickey"]
	}
	keepKeys := []string{"uin", "wxuin", "qm_keyst", "qqmusic_key", "p_skey", "skey", "psrf_qqrefresh_token", "wxrefresh_token", "login_type"}
	var parts []string
	for _, k := range keepKeys {
		if v := kv[k]; v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	cookieStr := strings.Join(parts, "; ")
	if cookieStr == "" {
		cookieStr = strings.TrimSpace(s)
	}
	return qqCredential{
		Cookie:       cookieStr,
		UIN:          uin,
		MusicKey:     key,
		RefreshKey:   kv["psrf_qqrefresh_token"],
		RefreshToken: kv["wxrefresh_token"],
		LoginType:    "cookie",
	}
}

func normalizeAvatarURL(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

func (p *plugin) fetchQQHomepageProfile(ctx context.Context, cred qqCredential) (nick, avatar, tier string, expired, ok bool) {
	_, lyricBase := p.bases()
	u := fmt.Sprintf("%s/rsc/fcgi-bin/fcg_get_profile_homepage.fcg?format=json&cid=205360838&reqfrom=1&reqtype=0&g_tk=%d", lyricBase, qqGTK(cred.MusicKey))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", "", false, false
	}
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("Origin", "https://y.qq.com")
	req.Header.Set("User-Agent", qqBrowserUA)
	if cred.Cookie != "" {
		req.Header.Set("Cookie", cred.Cookie)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return "", "", "", false, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", false, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", "", false, false
	}
	var res struct {
		Code int `json:"code"`
		Data struct {
			Creator struct {
				Nick    string `json:"nick"`
				HeadPic string `json:"headpic"`
				LvInfo  []struct {
					IconURL string `json:"iconurl"`
				} `json:"lvinfo"`
			} `json:"creator"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", "", "", false, false
	}
	if res.Code == 1000 || res.Code == -1001 {
		return "", "", "", true, false
	}
	if res.Code != 0 {
		return "", "", "", false, false
	}
	nick = strings.TrimSpace(res.Data.Creator.Nick)
	avatar = normalizeAvatarURL(res.Data.Creator.HeadPic)
	tier = "Free"
	for _, lv := range res.Data.Creator.LvInfo {
		icon := strings.ToLower(lv.IconURL)
		if icon == "" || strings.Contains(icon, "_g.") || strings.Contains(icon, "gray") || strings.Contains(icon, "grey") || strings.Contains(icon, "expire") {
			continue
		}
		if strings.Contains(icon, "svip") {
			tier = "SVIP"
			break
		}
		if strings.Contains(icon, "vip") {
			tier = "VIP"
		}
	}
	return nick, avatar, tier, false, nick != "" || avatar != ""
}

func (p *plugin) fetchQQProfile(ctx context.Context, cred qqCredential) (*pluginv1.AccountProfile, bool, error) {
	if cred.Cookie == "" && cred.MusicKey == "" {
		return nil, false, nil
	}
	uinNum, _ := strconv.ParseInt(cred.UIN, 10, 64)
	comm := map[string]any{
		"uin":      cred.UIN,
		"authst":   cred.MusicKey,
		"ct":       24,
		"cv":       0,
		"platform": "yqq",
		"g_tk":     qqGTK(cred.MusicKey),
	}
	if cred.LoginType == "wechat" || strings.Contains(cred.Cookie, "login_type=2") || strings.Contains(cred.Cookie, "wxuin=") {
		comm["tmeAppID"] = "qqmusic"
		comm["tmeLoginType"] = "1"
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.UserInfo.userInfoServer",
			"method": "GetUserBaseInfo",
			"param": map[string]any{
				"vec_uin": []int64{uinNum},
			},
		},
		"req_1": map[string]any{
			"module": "music.UserInfo.userInfoServer",
			"method": "GetLoginUserInfo",
			"param":  map[string]any{},
		},
	}
	raw, err := p.postMusicuWithCookie(ctx, body, cred.Cookie)
	if err != nil {
		return nil, false, err
	}
	var resp struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				MapUser map[string]struct {
					Nick     string `json:"nick"`
					HeadURL  string `json:"headurl"`
					Vip      int    `json:"vip"`
					GreenVip int    `json:"greenvip"`
					SuperVip int    `json:"supervip"`
				} `json:"map_user"`
			} `json:"data"`
		} `json:"req_0"`
		Req1 struct {
			Code int `json:"code"`
			Data struct {
				Nick     string `json:"nick"`
				HeadURL  string `json:"headurl"`
				HeadPic  string `json:"headpic"`
				Logo     string `json:"logo"`
				Vip      int    `json:"vip"`
				GreenVip int    `json:"greenvip"`
				SuperVip int    `json:"supervip"`
				SVip     int    `json:"svip"`
			} `json:"data"`
		} `json:"req_1"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, false, err
	}
	if resp.Code != 0 {
		return nil, false, nil
	}

	var nick, avatar, tier string
	for _, u := range resp.Req0.Data.MapUser {
		nick = strings.TrimSpace(u.Nick)
		avatar = normalizeAvatarURL(u.HeadURL)
		tier = "Free"
		switch {
		case u.SuperVip > 0:
			tier = "SVIP"
		case u.GreenVip > 0 || u.Vip > 0:
			tier = "VIP"
		}
		break
	}
	if nick == "" && resp.Req1.Code == 0 {
		nick = strings.TrimSpace(resp.Req1.Data.Nick)
		if avatar == "" {
			avatar = normalizeAvatarURL(firstNonEmpty(resp.Req1.Data.HeadURL, resp.Req1.Data.HeadPic, resp.Req1.Data.Logo))
		}
		if tier == "" && (nick != "" || resp.Req1.Data.Vip > 0 || resp.Req1.Data.GreenVip > 0 || resp.Req1.Data.SuperVip > 0 || resp.Req1.Data.SVip > 0) {
			tier = "Free"
			switch {
			case resp.Req1.Data.SuperVip > 0 || resp.Req1.Data.SVip > 0:
				tier = "SVIP"
			case resp.Req1.Data.GreenVip > 0 || resp.Req1.Data.Vip > 0:
				tier = "VIP"
			}
		}
	}

	// Enrich with c.y.qq.com profile homepage (works reliably for both WeChat and QQ cookies
	// and carries active VIP/SVIP level badges).
	var hpExpired bool
	if nick == "" || avatar == "" || tier == "" {
		hpNick, hpAvatar, hpTier, exp, ok := p.fetchQQHomepageProfile(ctx, cred)
		hpExpired = exp
		if ok {
			if nick == "" {
				nick = hpNick
			}
			if avatar == "" {
				avatar = hpAvatar
			}
			if tier == "" || (tier == "Free" && hpTier != "" && hpTier != "Free") {
				tier = hpTier
			}
		}
	}

	// If both userInfoServer and homepage report auth error (code 1000 / -1001), session expired.
	authFailed := (resp.Req0.Code == 1000 || resp.Req0.Code == -1001) &&
		(resp.Req1.Code == 1000 || resp.Req1.Code == -1001 || resp.Req1.Code == 0 && nick == "")
	if hpExpired && nick == "" {
		return nil, false, nil
	}
	if authFailed && nick == "" {
		return nil, false, nil
	}

	if nick == "" {
		nick = strings.TrimSpace(cred.Nick)
	}
	if avatar == "" {
		avatar = normalizeAvatarURL(cred.AvatarURL)
	}
	if nick != "" {
		if tier == "" {
			tier = "Connected"
		}
		subtitle := ""
		if cred.LoginType == "wechat" || strings.Contains(cred.Cookie, "login_type=2") {
			subtitle = "WeChat"
		} else if cred.UIN != "" {
			subtitle = "QQ " + cred.UIN
		}
		return pluginv1.AccountProfile_builder{
			AccountId:   proto.String(cred.UIN),
			DisplayName: proto.String(nick),
			AvatarUrl:   proto.String(avatar),
			Tier:        proto.String(tier),
			Subtitle:    proto.String(subtitle),
		}.Build(), true, nil
	}

	// If cookie has valid qm_keyst/qqmusic_key and endpoints returned no auth error, accept basic profile.
	if cred.MusicKey != "" {
		name := "QQ Music User"
		if cred.LoginType == "wechat" || strings.Contains(cred.Cookie, "login_type=2") {
			name = "WeChat User"
		} else if cred.UIN != "" {
			name = "QQ " + cred.UIN
		}
		return pluginv1.AccountProfile_builder{
			AccountId:   proto.String(cred.UIN),
			DisplayName: proto.String(name),
			AvatarUrl:   proto.String(avatar),
			Tier:        proto.String("Connected"),
		}.Build(), true, nil
	}
	return nil, false, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

type qqLoginExchangeResult struct {
	Cred      qqCredential
	Nick      string
	Logo      string
	ExpiresIn int64
}

func (p *plugin) parseMusicuLoginResp(raw []byte, cookies []*http.Cookie, loginType string) (qqLoginExchangeResult, error) {
	var resp struct {
		Code int `json:"code"`
		Req  struct {
			Code int `json:"code"`
			Data struct {
				MusicID      int64  `json:"musicid"`
				StrMusicID   string `json:"str_musicid"`
				EncryptUin   string `json:"encryptUin"`
				MusicKey     string `json:"musickey"`
				RefreshKey   string `json:"refresh_key"`
				RefreshToken string `json:"refresh_token"`
				OpenID       string `json:"openid"`
				Nick         string `json:"nick"`
				Logo         string `json:"logo"`
				KeyExpiresIn int64  `json:"keyExpiresIn"`
				ErrMsg       string `json:"errMsg"`
				ErrTip       string `json:"errtip"`
			} `json:"data"`
		} `json:"req"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return qqLoginExchangeResult{}, err
	}
	jar := map[string]string{}
	for _, c := range cookies {
		if c.Value != "" {
			jar[c.Name] = c.Value
		}
	}
	d := resp.Req.Data
	musicKey := d.MusicKey
	if musicKey == "" {
		musicKey = jar["qm_keyst"]
	}
	if musicKey == "" {
		musicKey = jar["qqmusic_key"]
	}
	if resp.Req.Code != 0 || musicKey == "" {
		detail := d.ErrTip
		if detail == "" {
			detail = d.ErrMsg
		}
		if detail != "" {
			return qqLoginExchangeResult{}, fmt.Errorf("QQ Music login exchange failed (code %d: %s)", resp.Req.Code, detail)
		}
		return qqLoginExchangeResult{}, fmt.Errorf("QQ Music login exchange failed (code %d)", resp.Req.Code)
	}
	uin := d.StrMusicID
	if uin == "" && d.MusicID > 0 {
		uin = strconv.FormatInt(d.MusicID, 10)
	}
	if uin == "" {
		uin = strings.TrimLeft(strings.TrimPrefix(jar["uin"], "o"), "0")
	}
	if uin == "" {
		uin = jar["wxuin"]
	}
	refreshKey := d.RefreshKey
	if refreshKey == "" {
		refreshKey = jar["psrf_qqrefresh_token"]
	}
	refreshToken := d.RefreshToken
	if refreshToken == "" {
		refreshToken = jar["wxrefresh_token"]
	}
	if uin != "" {
		jar["uin"] = uin
		if loginType == "wechat" {
			jar["wxuin"] = uin
		}
	}
	jar["qm_keyst"] = musicKey
	jar["qqmusic_key"] = musicKey
	if d.OpenID != "" {
		jar["wxopenid"] = d.OpenID
	}
	if d.EncryptUin != "" {
		jar["euin"] = d.EncryptUin
	}
	if refreshToken != "" {
		jar["wxrefresh_token"] = refreshToken
	}
	if refreshKey != "" {
		jar["psrf_qqrefresh_token"] = refreshKey
	}
	if loginType == "wechat" {
		jar["login_type"] = "2"
	} else {
		jar["login_type"] = "1"
	}
	orderedKeys := []string{"uin", "wxuin", "euin", "qm_keyst", "qqmusic_key", "wxopenid", "wxrefresh_token", "psrf_qqrefresh_token", "login_type"}
	var parts []string
	for _, k := range orderedKeys {
		if v := jar[k]; v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	return qqLoginExchangeResult{
		Cred: qqCredential{
			Cookie:       strings.Join(parts, "; "),
			UIN:          uin,
			MusicKey:     musicKey,
			RefreshKey:   refreshKey,
			RefreshToken: refreshToken,
			LoginType:    loginType,
			Nick:         strings.TrimSpace(d.Nick),
			AvatarURL:    normalizeAvatarURL(d.Logo),
		},
		Nick:      strings.TrimSpace(d.Nick),
		Logo:      normalizeAvatarURL(d.Logo),
		ExpiresIn: d.KeyExpiresIn,
	}, nil
}

func (p *plugin) exchangeWXCode(ctx context.Context, code string) (qqLoginExchangeResult, error) {
	body := map[string]any{
		"comm": map[string]any{
			"tmeAppID":     "qqmusic",
			"tmeLoginType": "1",
			"platform":     "yqq",
			"ct":           24,
			"cv":           0,
			"g_tk":         5381,
		},
		"req": map[string]any{
			"module": "music.login.LoginServer",
			"method": "Login",
			"param": map[string]any{
				"strAppid": "wx48db31d50e334801",
				"code":     code,
			},
		},
	}
	raw, cookies, err := p.postMusicuFull(ctx, body, "")
	if err != nil {
		return qqLoginExchangeResult{}, err
	}
	return p.parseMusicuLoginResp(raw, cookies, "wechat")
}

func (p *plugin) exchangeQQOAuthCode(ctx context.Context, code string) (qqLoginExchangeResult, error) {
	body := map[string]any{
		"comm": map[string]any{
			"platform": "yqq",
			"ct":       24,
			"cv":       0,
			"g_tk":     5381,
		},
		"req": map[string]any{
			"module": "QQConnectLogin.LoginServer",
			"method": "QQLogin",
			"param": map[string]any{
				"code": code,
			},
		},
	}
	raw, cookies, err := p.postMusicuFull(ctx, body, "")
	if err != nil {
		return qqLoginExchangeResult{}, err
	}
	return p.parseMusicuLoginResp(raw, cookies, "qq")
}

// ============================================================================
// AccountLinkService
// ============================================================================

func (p *plugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
	return pluginv1.ListAccountProvidersResponse_builder{
		Providers: []*pluginv1.AccountProviderInfo{
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("qq"),
				Name:           proto.String("QQ Music"),
				Description:    proto.String("Scan with QQ or WeChat to sync personal playlists and unlock VIP playback, with automatic background session refresh."),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(true),
				Methods: []*pluginv1.AccountLoginMethod{
					pluginv1.AccountLoginMethod_builder{
						Id:          proto.String("qr_qq"),
						Name:        proto.String("QQ QR Code"),
						Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_QR.Enum(),
						Description: proto.String("Scan with the QQ mobile app"),
					}.Build(),
					pluginv1.AccountLoginMethod_builder{
						Id:          proto.String("qr_wechat"),
						Name:        proto.String("WeChat QR Code"),
						Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_QR.Enum(),
						Description: proto.String("Scan with WeChat"),
					}.Build(),
					pluginv1.AccountLoginMethod_builder{
						Id:          proto.String("cookie"),
						Name:        proto.String("Smart Cookie Paste"),
						Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_COOKIE.Enum(),
						Description: proto.String("Paste Cookie header or qm_keyst from y.qq.com"),
						Advanced:    proto.Bool(true),
					}.Build(),
				},
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) StartAccountLogin(ctx context.Context, req *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	if req.GetProvider() != "qq" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	switch req.GetMethod() {
	case "qr_qq":
		u := fmt.Sprintf("%s/ptqrshow?appid=716027609&e=2&l=M&s=3&d=72&v=4&t=%d&daid=383&pt_3rd_aid=100497308", p.ptloginBase(), time.Now().UnixMilli())
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Referer", "https://xui.ptlogin2.qq.com/")
		httpReq.Header.Set("User-Agent", qqBrowserUA)
		resp, err := p.client().Do(httpReq)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "fetch QQ QR code: %v", err).WithCause(err)
		}
		defer resp.Body.Close()
		pngBytes, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "read QQ QR image: %v", err).WithCause(err)
		}
		var qrsig string
		for _, c := range resp.Cookies() {
			if c.Name == "qrsig" {
				qrsig = c.Value
				break
			}
		}
		if qrsig == "" || len(pngBytes) == 0 {
			return nil, connect.NewError(connect.CodeUnavailable, "QQ login server did not return a QR code session")
		}
		stRaw, _ := json.Marshal(qqLoginState{QRSig: qrsig})
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(string(stRaw)),
				PollAfterMs: proto.Int32(2000),
				Qr: pluginv1.AccountLoginQR_builder{
					ImagePng: pngBytes,
					Hint:     proto.String("Open QQ mobile app and scan this QR code"),
				}.Build(),
				Message: proto.String("Waiting for QQ scan..."),
			}.Build(),
		}.Build(), nil

	case "qr_wechat":
		u := p.wxOpenBase() + "/connect/qrconnect?appid=wx48db31d50e334801&redirect_uri=" +
			url.QueryEscape("https://y.qq.com/portal/wx_redirect.html?login_type=2&surl=https://y.qq.com/") +
			"&response_type=code&scope=snsapi_login&state=STATE#wechat_redirect"
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		resp, err := p.client().Do(httpReq)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "fetch WeChat QR page: %v", err).WithCause(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		m := wxUUIDRE.FindSubmatch(body)
		if len(m) < 2 {
			return nil, connect.NewError(connect.CodeUnavailable, "WeChat login page did not return a QR UUID")
		}
		uuid := string(m[1])
		// Fetch the QR PNG too so clients can display either vector or native WeChat QR image.
		var pngBytes []byte
		if imgReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.wxOpenBase()+"/connect/qrcode/"+uuid, nil); err == nil {
			if imgResp, err := p.client().Do(imgReq); err == nil {
				pngBytes, _ = io.ReadAll(io.LimitReader(imgResp.Body, 512<<10))
				_ = imgResp.Body.Close()
			}
		}
		stRaw, _ := json.Marshal(qqLoginState{UUID: uuid})
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(string(stRaw)),
				PollAfterMs: proto.Int32(300),
				Qr: pluginv1.AccountLoginQR_builder{
					Content:  proto.String("https://open.weixin.qq.com/connect/confirm?uuid=" + uuid),
					ImagePng: pngBytes,
					Hint:     proto.String("Open WeChat and scan this QR code"),
				}.Build(),
				Message: proto.String("Waiting for WeChat scan..."),
			}.Build(),
		}.Build(), nil

	case "cookie":
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("cookie"),
					Message:     proto.String("Paste your QQ Music Cookie"),
					Placeholder: proto.String("uin=...; qm_keyst=... (or full Cookie header from y.qq.com)"),
					Secret:      proto.Bool(true),
					Multiline:   proto.Bool(true),
					Help:        proto.String("Mavio automatically extracts uin, qm_keyst / qqmusic_key and refresh tokens from your pasted Cookie header."),
				}.Build(),
			}.Build(),
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported login method %q", req.GetMethod())
	}
}

func (p *plugin) PollAccountLogin(ctx context.Context, req *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	if req.GetProvider() != "qq" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var st qqLoginState
	if err := json.Unmarshal([]byte(req.GetState()), &st); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid QQ login state")
	}

	switch req.GetMethod() {
	case "qr_qq":
		if st.QRSig == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing qrsig")
		}
		tok := hash33(st.QRSig)
		u := fmt.Sprintf("%s/ptqrlogin?u1=%s&ptqrtoken=%d&ptredirect=0&h=1&t=1&g=1&from_ui=1&ptlang=2052&action=0-0-%d&js_ver=20102616&js_type=1&login_sig=&pt_uistyle=40&aid=716027609&daid=383&pt_3rd_aid=100497308&",
			p.ptloginBase(), url.QueryEscape("https://graph.qq.com/oauth2.0/login_jump"), tok, time.Now().UnixMilli())
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Cookie", "qrsig="+st.QRSig)
		httpReq.Header.Set("Referer", "https://xui.ptlogin2.qq.com/")
		httpReq.Header.Set("User-Agent", qqBrowserUA)
		resp, err := p.client().Do(httpReq)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "poll QQ QR: %v", err).WithCause(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		fields := parsePtuiCB(string(body))
		if len(fields) < 5 {
			return nil, connect.NewError(connect.CodeUnavailable, "unexpected QQ login response")
		}
		code := fields[0]
		redirectURL := fields[2]
		msg := fields[4]
		nick := ""
		if len(fields) > 5 {
			nick = fields[5]
		}
		switch code {
		case "66":
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
					State:       proto.String(req.GetState()),
					PollAfterMs: proto.Int32(2000),
					Message:     proto.String("Waiting for QQ scan..."),
				}.Build(),
			}.Build(), nil
		case "67":
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:         pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SCANNED.Enum(),
					State:          proto.String(req.GetState()),
					PollAfterMs:    proto.Int32(1500),
					ScannedProfile: pluginv1.AccountProfile_builder{DisplayName: proto.String(nick)}.Build(),
					Message:        proto.String("Scanned — confirm sign-in on your phone"),
				}.Build(),
			}.Build(), nil
		case "65":
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_EXPIRED.Enum(),
					Message: proto.String("QQ QR code expired. Generate a new QR code to retry."),
				}.Build(),
			}.Build(), nil
		case "0":
			res, err := p.finishQQRedirect(ctx, redirectURL, resp.Cookies())
			if err != nil {
				return pluginv1.PollAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String(err.Error()),
					}.Build(),
				}.Build(), nil
			}
			prof, ok, _ := p.fetchQQProfile(ctx, res.Cred)
			if !ok {
				name := res.Nick
				if name == "" {
					name = nick
				}
				if name == "" {
					name = "QQ User"
				}
				prof = pluginv1.AccountProfile_builder{
					AccountId:   proto.String(res.Cred.UIN),
					DisplayName: proto.String(name),
					AvatarUrl:   proto.String(res.Logo),
				}.Build()
			} else {
				if prof.GetDisplayName() == "" {
					if res.Nick != "" {
						prof.SetDisplayName(res.Nick)
					} else if nick != "" {
						prof.SetDisplayName(nick)
					}
				}
				if prof.GetAvatarUrl() == "" && res.Logo != "" {
					prof.SetAvatarUrl(res.Logo)
				}
			}
			expires := 7 * 24 * time.Hour
			if res.ExpiresIn > 0 {
				expires = time.Duration(res.ExpiresIn) * time.Second
			}
			credRaw, _ := json.Marshal(res.Cred)
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
					Message: proto.String("Connected to QQ Music"),
					Result: pluginv1.AccountCredentialResult_builder{
						CredentialJson: proto.String(string(credRaw)),
						Profile:        prof,
						Renewable:      proto.Bool(true),
						ExpiresAt:      timestamppb.New(time.Now().Add(expires)),
					}.Build(),
				}.Build(),
			}.Build(), nil
		default:
			if msg == "" {
				msg = "QQ login failed (code " + code + ")"
			}
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String(msg),
				}.Build(),
			}.Build(), nil
		}

	case "qr_wechat":
		if st.UUID == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing WeChat QR UUID")
		}
		u := fmt.Sprintf("%s/connect/l/qrconnect?uuid=%s", p.wxLpBase(), url.QueryEscape(st.UUID))
		if st.Last != "" {
			u += "&last=" + url.QueryEscape(st.Last)
		}
		u += fmt.Sprintf("&_=%d", time.Now().UnixMilli())
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Referer", "https://open.weixin.qq.com/")
		httpReq.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
		resp, err := p.client().Do(httpReq)
		if err != nil {
			// WeChat's long-poll holds the connection open ~15-25s waiting for scan/confirm;
			// treat a long-poll timeout as a normal 408 and immediately re-poll.
			if ctx.Err() == nil && (strings.Contains(err.Error(), "Timeout") || strings.Contains(err.Error(), "deadline exceeded")) {
				return pluginv1.PollAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
						State:       proto.String(req.GetState()),
						PollAfterMs: proto.Int32(500),
						Message:     proto.String("Waiting for WeChat scan..."),
					}.Build(),
				}.Build(), nil
			}
			return nil, connect.Errorf(connect.CodeUnavailable, "poll WeChat QR: %v", err).WithCause(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode != http.StatusOK {
			return nil, connect.Errorf(connect.CodeUnavailable, "WeChat QR poll returned HTTP %d", resp.StatusCode)
		}
		em := wxErrRE.FindSubmatch(body)
		if len(em) < 2 {
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
					State:       proto.String(req.GetState()),
					PollAfterMs: proto.Int32(1500),
					Message:     proto.String("Waiting for WeChat scan..."),
				}.Build(),
			}.Build(), nil
		}
		switch string(em[1]) {
		case "408":
			nextState, _ := json.Marshal(qqLoginState{UUID: st.UUID})
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
					State:       proto.String(string(nextState)),
					PollAfterMs: proto.Int32(500),
					Message:     proto.String("Waiting for WeChat scan..."),
				}.Build(),
			}.Build(), nil
		case "404":
			// Pass last=404 on the next long-poll so WeChat blocks until confirmation (405).
			nextState, _ := json.Marshal(qqLoginState{UUID: st.UUID, Last: "404"})
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SCANNED.Enum(),
					State:       proto.String(string(nextState)),
					PollAfterMs: proto.Int32(300),
					Message:     proto.String("Scanned with WeChat — confirm sign-in on your phone"),
				}.Build(),
			}.Build(), nil
		case "403":
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_EXPIRED.Enum(),
					Message: proto.String("WeChat sign-in was canceled on your phone. Generate a new QR code to retry."),
				}.Build(),
			}.Build(), nil
		case "402", "500":
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_EXPIRED.Enum(),
					Message: proto.String("WeChat QR code expired. Generate a new QR code to retry."),
				}.Build(),
			}.Build(), nil
		case "405":
			cm := wxCodeRE.FindSubmatch(body)
			if len(cm) < 2 || len(cm[1]) == 0 {
				return pluginv1.PollAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String("WeChat confirmed login without authorization code"),
					}.Build(),
				}.Build(), nil
			}
			res, err := p.exchangeWXCode(ctx, string(cm[1]))
			if err != nil {
				return pluginv1.PollAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String(err.Error()),
					}.Build(),
				}.Build(), nil
			}
			prof, ok, _ := p.fetchQQProfile(ctx, res.Cred)
			if !ok {
				name := res.Nick
				if name == "" {
					name = "QQ Music (WeChat)"
				}
				prof = pluginv1.AccountProfile_builder{
					AccountId:   proto.String(res.Cred.UIN),
					DisplayName: proto.String(name),
					AvatarUrl:   proto.String(res.Logo),
				}.Build()
			} else {
				if prof.GetDisplayName() == "" && res.Nick != "" {
					prof.SetDisplayName(res.Nick)
				}
				if prof.GetAvatarUrl() == "" && res.Logo != "" {
					prof.SetAvatarUrl(res.Logo)
				}
			}
			expires := 7 * 24 * time.Hour
			if res.ExpiresIn > 0 {
				expires = time.Duration(res.ExpiresIn) * time.Second
			}
			credRaw, _ := json.Marshal(res.Cred)
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
					Message: proto.String("Connected to QQ Music via WeChat"),
					Result: pluginv1.AccountCredentialResult_builder{
						CredentialJson: proto.String(string(credRaw)),
						Profile:        prof,
						Renewable:      proto.Bool(true),
						ExpiresAt:      timestamppb.New(time.Now().Add(expires)),
					}.Build(),
				}.Build(),
			}.Build(), nil
		default:
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("WeChat login failed (code " + string(em[1]) + ")"),
				}.Build(),
			}.Build(), nil
		}

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "method %q does not support polling", req.GetMethod())
	}
}

func (p *plugin) finishQQRedirect(ctx context.Context, redirectURL string, initial []*http.Cookie) (qqLoginExchangeResult, error) {
	jar := map[string]string{}
	for _, c := range initial {
		if c.Value != "" {
			jar[c.Name] = c.Value
		}
	}
	noFollow := &http.Client{
		Transport: p.client().Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if redirectURL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, redirectURL, nil)
		if err != nil {
			return qqLoginExchangeResult{}, fmt.Errorf("build QQ check_sig request: %w", err)
		}
		req.Header.Set("User-Agent", qqBrowserUA)
		req.Header.Set("Referer", "https://xui.ptlogin2.qq.com/")
		resp, err := noFollow.Do(req)
		if err != nil {
			return qqLoginExchangeResult{}, fmt.Errorf("QQ check_sig request failed: %w", err)
		}
		for _, c := range resp.Cookies() {
			if c.Value != "" {
				jar[c.Name] = c.Value
			}
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
	}
	var pairs []string
	for k, v := range jar {
		pairs = append(pairs, k+"="+v)
	}
	cookieHeader := strings.Join(pairs, "; ")
	// Real QQ ptqrlogin check_sig sets p_skey on graph.qq.com; complete the OAuth2
	// authorize -> QQConnectLogin.LoginServer.QQLogin exchange to obtain qm_keyst.
	if pSkey := jar["p_skey"]; pSkey != "" && jar["qm_keyst"] == "" && jar["qqmusic_key"] == "" {
		now := time.Now()
		ui := fmt.Sprintf("%08X-%04X-4%03X-A%03X-%012X",
			uint32(now.Unix()), uint16(now.Nanosecond()>>16), uint16(now.Nanosecond()&0xfff),
			uint16(now.UnixMilli()&0xfff), uint64(now.UnixNano())&0xffffffffffff)
		form := url.Values{
			"response_type": {"code"},
			"client_id":     {"100497308"},
			"redirect_uri":  {"https://y.qq.com/portal/wx_redirect.html?login_type=1&surl=https://y.qq.com/"},
			"scope":         {""},
			"state":         {""},
			"switch":        {""},
			"from_ptlogin":  {"1"},
			"src":           {"1"},
			"update_auth":   {"1"},
			"openapi":       {"1010"},
			"g_tk":          {strconv.FormatInt(qqGTK(pSkey), 10)},
			"auth_time":     {strconv.FormatInt(now.UnixMilli(), 10)},
			"ui":            {ui},
		}
		authReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.qqGraphBase()+"/oauth2.0/authorize", strings.NewReader(form.Encode()))
		if err != nil {
			return qqLoginExchangeResult{}, fmt.Errorf("build QQ OAuth authorize request: %w", err)
		}
		authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		authReq.Header.Set("Cookie", cookieHeader)
		authReq.Header.Set("Origin", "https://graph.qq.com")
		authReq.Header.Set("Referer", "https://graph.qq.com/oauth2.0/show?which=Login&display=pc&response_type=code&client_id=100497308&redirect_uri=https%3A%2F%2Fy.qq.com%2Fportal%2Fwx_redirect.html%3Flogin_type%3D1%26surl%3Dhttps%3A%2F%2Fy.qq.com%2F")
		authReq.Header.Set("User-Agent", qqBrowserUA)
		authResp, err := noFollow.Do(authReq)
		if err != nil {
			return qqLoginExchangeResult{}, fmt.Errorf("QQ OAuth authorize failed: %w", err)
		}
		loc := authResp.Header.Get("Location")
		body, _ := io.ReadAll(io.LimitReader(authResp.Body, 64<<10))
		_ = authResp.Body.Close()

		var code string
		if u, err := url.Parse(loc); err == nil {
			code = u.Query().Get("code")
		}
		if code == "" {
			if m := qqCodeRE.FindSubmatch(body); len(m) == 2 {
				code = string(m[1])
			}
		}
		if code == "" {
			return qqLoginExchangeResult{}, fmt.Errorf("QQ OAuth authorize did not return an authorization code (status %d)", authResp.StatusCode)
		}
		return p.exchangeQQOAuthCode(ctx, code)
	}
	cred := parseQQCookieInput(cookieHeader)
	cred.LoginType = "qq"
	if cred.Cookie == "" {
		return qqLoginExchangeResult{}, fmt.Errorf("QQ login returned no session cookies")
	}
	return qqLoginExchangeResult{Cred: cred}, nil
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	if req.GetProvider() != "qq" || req.GetMethod() != "cookie" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "unsupported prompt method")
	}
	cred := parseQQCookieInput(req.GetValue())
	if cred.MusicKey == "" && cred.UIN == "" {
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String("Could not find qm_keyst, qqmusic_key or uin in the pasted cookie"),
			}.Build(),
		}.Build(), nil
	}
	prof, ok, err := p.fetchQQProfile(ctx, cred)
	if err != nil || !ok {
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String("QQ Music cookie verification failed — check that qm_keyst and uin are fresh"),
			}.Build(),
		}.Build(), nil
	}
	raw, _ := json.Marshal(cred)
	return pluginv1.AnswerAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
			Message: proto.String("Connected to QQ Music"),
			Result: pluginv1.AccountCredentialResult_builder{
				CredentialJson: proto.String(string(raw)),
				Profile:        prof,
				Renewable:      proto.Bool(cred.RefreshKey != "" || cred.RefreshToken != ""),
				ExpiresAt:      timestamppb.New(time.Now().Add(7 * 24 * time.Hour)),
			}.Build(),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) VerifyAccount(ctx context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	if req.GetProvider() != "qq" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred qqCredential
	if req.GetCredentialJson() == "" || json.Unmarshal([]byte(req.GetCredentialJson()), &cred) != nil || (cred.Cookie == "" && cred.MusicKey == "") {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED.Enum(),
			Message: proto.String("Anonymous mode active (charts, metadata and lyrics work without signing in)"),
		}.Build(), nil
	}
	prof, ok, err := p.fetchQQProfile(ctx, cred)
	if err != nil {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_ERROR.Enum(),
			Message: proto.String(err.Error()),
		}.Build(), nil
	}
	if !ok {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED.Enum(),
			Message: proto.String("QQ Music session expired — scan QR code again to reconnect"),
		}.Build(), nil
	}
	return pluginv1.VerifyAccountResponse_builder{
		Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
		Profile: prof,
		Message: proto.String("Session active"),
		Diagnostics: []*pluginv1.AccountDiagnostic{
			pluginv1.AccountDiagnostic_builder{Key: proto.String("uin"), Label: proto.String("UIN"), Value: proto.String(cred.UIN), Ok: proto.Bool(cred.UIN != "")}.Build(),
			pluginv1.AccountDiagnostic_builder{Key: proto.String("tier"), Label: proto.String("Membership"), Value: proto.String(prof.GetTier()), Ok: proto.Bool(true)}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) RefreshAccount(ctx context.Context, req *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	var cred qqCredential
	if err := json.Unmarshal([]byte(req.GetCredentialJson()), &cred); err != nil || cred.MusicKey == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "missing QQ Music key")
	}
	loginType := 2
	if cred.LoginType == "wechat" {
		loginType = 1
	}
	tryRefresh := func(module string) (musicKey, refreshKey, refreshToken string, err error) {
		body := map[string]any{
			"comm": map[string]any{
				"ct":           11,
				"cv":           14090008,
				"v":            14090008,
				"chid":         "10003505",
				"tmeAppID":     "qqmusic",
				"qq":           cred.UIN,
				"authst":       cred.MusicKey,
				"tmeLoginType": loginType,
			},
			"req_0": map[string]any{
				"module": module,
				"method": "Login",
				"param": map[string]any{
					"str_musicid":         cred.UIN,
					"musickey":            cred.MusicKey,
					"refresh_key":         cred.RefreshKey,
					"refresh_token":       cred.RefreshToken,
					"loginMode":           2,
					"onlyNeedAccessToken": 0,
				},
			},
		}
		raw, err := p.postMusicuWithCookie(ctx, body, cred.Cookie)
		if err != nil {
			return "", "", "", err
		}
		var resp struct {
			Req0 struct {
				Code int `json:"code"`
				Data struct {
					MusicKey     string `json:"musickey"`
					RefreshKey   string `json:"refresh_key"`
					RefreshToken string `json:"refresh_token"`
				} `json:"data"`
			} `json:"req_0"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil || resp.Req0.Code != 0 || resp.Req0.Data.MusicKey == "" {
			return "", "", "", connect.NewError(connect.CodeUnauthenticated, "QQ Music session could not be refreshed; please scan again")
		}
		return resp.Req0.Data.MusicKey, resp.Req0.Data.RefreshKey, resp.Req0.Data.RefreshToken, nil
	}

	// Prefer music.login.LoginServer.Login (loginMode=2, works for both QQ and WeChat);
	// fall back to QQConnectLogin.LoginServer.Login for legacy sessions/mocks.
	mk, rk, rt, err := tryRefresh("music.login.LoginServer")
	if err != nil {
		mk, rk, rt, err = tryRefresh("QQConnectLogin.LoginServer")
	}
	if err != nil {
		if strings.Contains(err.Error(), "could not be refreshed") {
			return nil, err
		}
		return nil, connect.Errorf(connect.CodeUnavailable, "refresh QQ session: %v", err).WithCause(err)
	}
	cred.MusicKey = mk
	if rk != "" {
		cred.RefreshKey = rk
	}
	if rt != "" {
		cred.RefreshToken = rt
	}
	cred.Cookie = fmt.Sprintf("uin=%s; qqmusic_uin=%s; qm_keyst=%s; qqmusic_key=%s", cred.UIN, cred.UIN, cred.MusicKey, cred.MusicKey)
	prof, _, _ := p.fetchQQProfile(ctx, cred)
	credJSON, _ := json.Marshal(cred)
	return pluginv1.RefreshAccountResponse_builder{
		CredentialJson: proto.String(string(credJSON)),
		Profile:        prof,
		ExpiresAt:      timestamppb.New(time.Now().Add(3 * 24 * time.Hour)),
	}.Build(), nil
}

func (p *plugin) postMusicuWithCookie(ctx context.Context, body map[string]any, cookie string) ([]byte, error) {
	raw, _, err := p.postMusicuFull(ctx, body, cookie)
	return raw, err
}

func (p *plugin) postMusicuFull(ctx context.Context, body map[string]any, cookie string) ([]byte, []*http.Cookie, error) {
	apiBase, _ := p.bases()
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/cgi-bin/musicu.fcg", bytes.NewReader(rawBody))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("Origin", "https://y.qq.com")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("qqmusic status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return raw, resp.Cookies(), err
}
