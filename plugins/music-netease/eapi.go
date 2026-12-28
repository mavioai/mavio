package main

import (
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultEAPIBase = "https://interfacepc.music.163.com"
	eapiAESKey      = "e82ckenh8dichen8"
	eapiAppVer      = "3.1.17.204416"
	eapiDesktopUA   = "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Safari/537.36 Chrome/91.0.4472.164 NeteaseMusicDesktop/" + eapiAppVer
)

type neteaseAPIError struct {
	Code    int
	Message string
}

func (e *neteaseAPIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("netease api error %d: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("netease api error %d", e.Code)
}

func generateNeteaseDeviceID() string {
	var b [26]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123"
	}
	return strings.ToUpper(hex.EncodeToString(b[:]))
}

func (p *plugin) eapiBase() string {
	base := p.apiBase()
	if base != defaultAPIBase {
		return base
	}
	return defaultEAPIBase
}

func (p *plugin) currentNMTID() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.nmtid
}

func (p *plugin) updateNMTID(cookies []*http.Cookie) {
	for _, c := range cookies {
		if c.Name == "NMTID" && c.Value != "" {
			p.mu.Lock()
			p.nmtid = c.Value
			p.mu.Unlock()
			return
		}
	}
}

func parseCookieMap(cookie string) map[string]string {
	out := map[string]string{}
	for _, seg := range strings.Split(cookie, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(seg), "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

func aesECBEncryptHex(plain, key []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	buf := make([]byte, len(plain)+pad)
	copy(buf, plain)
	for i := len(plain); i < len(buf); i++ {
		buf[i] = byte(pad)
	}
	dst := make([]byte, len(buf))
	for off := 0; off < len(buf); off += aes.BlockSize {
		block.Encrypt(dst[off:off+aes.BlockSize], buf[off:off+aes.BlockSize])
	}
	return strings.ToUpper(hex.EncodeToString(dst)), nil
}

func eapiEncrypt(apiPath string, params map[string]any, header map[string]string) (string, error) {
	body := make(map[string]any, len(params)+2)
	for k, v := range params {
		body[k] = v
	}
	body["header"] = header
	body["e_r"] = false

	rawJSON, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	sum := md5.Sum([]byte("nobody" + apiPath + "use" + string(rawJSON) + "md5forencrypt"))
	digest := hex.EncodeToString(sum[:])
	message := apiPath + "-36cd479b6b5-" + string(rawJSON) + "-36cd479b6b5-" + digest
	return aesECBEncryptHex([]byte(message), []byte(eapiAESKey))
}

func (p *plugin) postEAPIOnce(ctx context.Context, apiPath string, params map[string]any, cookie string) ([]byte, error) {
	raw, _, err := p.postEAPIFull(ctx, apiPath, params, cookie, nil)
	return raw, err
}

func (p *plugin) postEAPIFull(ctx context.Context, apiPath string, params map[string]any, cookie string, allowedCodes []int) ([]byte, []*http.Cookie, error) {
	now := time.Now()
	nowMs := now.UnixMilli()
	header := map[string]string{
		"osver":       "Microsoft-Windows-10-Professional-build-19045-64bit",
		"os":          "pc",
		"appver":      eapiAppVer,
		"versioncode": "140",
		"resolution":  "1920x1080",
		"channel":     "netease",
		"deviceId":    p.deviceID,
		"mobilename":  "",
		"buildver":    strconv.FormatInt(now.Unix(), 10),
		"requestId":   fmt.Sprintf("%d_%04d", nowMs, nowMs%1000),
		"__csrf":      "",
	}
	if nmtid := p.currentNMTID(); nmtid != "" {
		header["NMTID"] = nmtid
	}
	for k, v := range parseCookieMap(cookie) {
		if k == "MUSIC_U" || k == "__csrf" || k == "NMTID" {
			header[k] = v
		}
	}

	encrypted, err := eapiEncrypt(apiPath, params, header)
	if err != nil {
		return nil, nil, err
	}

	eapiPath := strings.Replace(apiPath, "/api/", "/eapi/", 1)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.eapiBase()+eapiPath, strings.NewReader("params="+encrypted))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", eapiDesktopUA)
	req.Header.Set("Referer", "https://music.163.com/")

	cookieParts := make([]string, 0, len(header))
	for k, v := range header {
		cookieParts = append(cookieParts, url.QueryEscape(k)+"="+url.QueryEscape(v))
	}
	req.Header.Set("Cookie", strings.Join(cookieParts, "; "))

	resp, err := p.client().Do(req)
	if err != nil {
		return nil, nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	cookies := resp.Cookies()
	p.updateNMTID(cookies)
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, nil, readErr
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("netease eapi status %d", resp.StatusCode)
	}
	var envelope struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.Code != 0 && envelope.Code != 200 && !slices.Contains(allowedCodes, envelope.Code) {
		msg := envelope.Message
		if msg == "" {
			msg = envelope.Msg
		}
		return nil, nil, &neteaseAPIError{Code: envelope.Code, Message: msg}
	}
	return raw, cookies, nil
}

// postEAPI sends a desktop EAPI request to interfacepc.music.163.com.
// When retryOn460 is true, a single delayed retry is performed on -460/460
// risk-control responses after refreshing any rotated NMTID cookie.
func (p *plugin) postEAPI(ctx context.Context, apiPath string, params map[string]any, retryOn460 bool) ([]byte, error) {
	cookie := p.resolvedCookie(ctx)
	attempts := 1
	if retryOn460 {
		attempts = 2
	}
	var lastErr error
	for attempt := range attempts {
		raw, err := p.postEAPIOnce(ctx, apiPath, params, cookie)
		if err == nil {
			return raw, nil
		}
		lastErr = err
		var apiErr *neteaseAPIError
		if !retryOn460 || attempt+1 >= attempts || !errors.As(err, &apiErr) || (apiErr.Code != 460 && apiErr.Code != -460) {
			return nil, err
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return nil, lastErr
}
