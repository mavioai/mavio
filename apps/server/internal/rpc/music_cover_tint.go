package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	_ "golang.org/x/image/webp"

	"github.com/mavioai/mavio/libs/imaging"
)

// MusicCoverTintPath is the endpoint returning the dominant RGB color of an
// online music cover image so browser clients avoid third-party CDN CORS blocks.
const MusicCoverTintPath = "/music/cover-tint"

const (
	maxCoverTintBytes = 2 << 20
	maxCoverTintCache = 512
	coverTintTimeout  = 5 * time.Second
)

type coverRGB struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
}

// safeMusicDialContext resolves hostnames inside DialContext and rejects any
// loopback, private, link-local, or unspecified IP before connecting, closing
// DNS rebinding TOCTOU windows. When allowPrivate is true (tests only),
// loopback/private addresses are permitted.
func safeMusicDialContext(allowPrivate *bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if allowPrivate != nil && *allowPrivate {
			return dialer.DialContext(ctx, network, addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if host == "" || strings.EqualFold(host, "localhost") {
			return nil, net.InvalidAddrError("loopback")
		}
		if ip, perr := netip.ParseAddr(host); perr == nil {
			if isDisallowedAddr(ip) {
				return nil, net.InvalidAddrError("private")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		var allowed []netip.Addr
		for _, ip := range ips {
			if isDisallowedAddr(ip) {
				return nil, net.InvalidAddrError("private")
			}
			allowed = append(allowed, ip)
		}
		if len(allowed) == 0 {
			return nil, net.InvalidAddrError("unresolved")
		}
		var lastErr error
		for _, ip := range allowed {
			conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if derr == nil {
				return conn, nil
			}
			lastErr = derr
		}
		return nil, lastErr
	}
}

// safeMusicCheckRedirect validates redirect schemes/hosts and strips sensitive
// credentials whenever a redirect crosses host boundaries.
func safeMusicCheckRedirect(allowPrivate *bool, maxHops int) func(req *http.Request, via []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxHops {
			return http.ErrUseLastResponse
		}
		if req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
			return net.InvalidAddrError("invalid redirect scheme")
		}
		if allowPrivate == nil || !*allowPrivate {
			if err := rejectPrivateHost(req.Context(), req.URL.Hostname()); err != nil {
				return err
			}
		}
		if len(via) > 0 && !strings.EqualFold(req.URL.Hostname(), via[len(via)-1].URL.Hostname()) {
			req.Header.Del("Cookie")
			req.Header.Del("Authorization")
			req.Header.Del("Referer")
		}
		return nil
	}
}

// CoverTintHandler serves GET /music/cover-tint?url=<cover_url>, returning the
// cover's most vivid dominant RGB color using libs/imaging.ExtractPalette with
// the 18-hue-bucket vivid fallback.
func (s *MusicDiscoverService) CoverTintHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		raw := strings.TrimSpace(r.URL.Query().Get("url"))
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			http.Error(w, "invalid url", http.StatusBadRequest)
			return
		}

		s.mu.Lock()
		cached, ok := s.tints[raw]
		s.mu.Unlock()
		if ok {
			writeCoverTintJSON(w, cached)
			return
		}

		if !s.allowPrivateHosts {
			if err := rejectPrivateHost(r.Context(), parsed.Hostname()); err != nil {
				http.Error(w, "forbidden host", http.StatusForbidden)
				return
			}
		}

		ctx, cancel := context.WithTimeout(r.Context(), coverTintTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			http.Error(w, "invalid url", http.StatusBadRequest)
			return
		}
		req.Header.Set("User-Agent", musicDefaultProxyUA)

		client := s.tintClient
		if client == nil {
			client = s.httpClient
		}
		resp, err := client.Do(req)
		if err != nil {
			slog.WarnContext(r.Context(), "fetch cover for dominant color", "url", raw, "err", err)
			http.Error(w, "upstream image unavailable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			http.Error(w, "upstream image error", http.StatusBadGateway)
			return
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverTintBytes))
		if err != nil {
			http.Error(w, "read image failed", http.StatusBadGateway)
			return
		}
		img, _, err := image.Decode(bytes.NewReader(body))
		if err != nil {
			http.Error(w, "decode image failed", http.StatusUnprocessableEntity)
			return
		}

		rgb := dominantCoverColor(img)
		if pal, perr := imaging.ExtractPalette(img); perr == nil {
			if pr, pg, pb, ok := parseHexRGB(pal.Vibrant); ok {
				rgb = coverRGB{R: pr, G: pg, B: pb}
			} else if pr, pg, pb, ok := parseHexRGB(pal.Dominant); ok {
				rgb = coverRGB{R: pr, G: pg, B: pb}
			}
		}

		s.mu.Lock()
		if s.tints == nil {
			s.tints = make(map[string]coverRGB)
		}
		if len(s.tints) >= maxCoverTintCache {
			clear(s.tints)
		}
		s.tints[raw] = rgb
		s.mu.Unlock()

		writeCoverTintJSON(w, rgb)
	})
}

func parseHexRGB(hexStr string) (uint8, uint8, uint8, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	var vals [3]uint8
	for i := range 3 {
		var v uint8
		for j := range 2 {
			c := s[i*2+j]
			var d uint8
			switch {
			case c >= '0' && c <= '9':
				d = c - '0'
			case c >= 'a' && c <= 'f':
				d = c - 'a' + 10
			case c >= 'A' && c <= 'F':
				d = c - 'A' + 10
			default:
				return 0, 0, 0, false
			}
			v = v*16 + d
		}
		vals[i] = v
	}
	return vals[0], vals[1], vals[2], true
}

func writeCoverTintJSON(w http.ResponseWriter, rgb coverRGB) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(rgb)
}

func rejectPrivateHost(ctx context.Context, host string) error {
	if host == "" || strings.EqualFold(host, "localhost") {
		return net.InvalidAddrError("loopback")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if isDisallowedAddr(addr) {
			return net.InvalidAddrError("private")
		}
		return nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return err
	}
	for _, a := range addrs {
		if isDisallowedAddr(a) {
			return net.InvalidAddrError("private")
		}
	}
	return nil
}

func isDisallowedAddr(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsUnspecified()
}

// shrinkCover averages img down to n×n pixels (matching mygo-music artwork.go shrink).
func shrinkCover(img image.Image, n int) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			x0, x1 := b.Min.X+x*b.Dx()/n, b.Min.X+(x+1)*b.Dx()/n
			y0, y1 := b.Min.Y+y*b.Dy()/n, b.Min.Y+(y+1)*b.Dy()/n
			var r, g, bl, cnt uint32
			for yy := y0; yy < max(y1, y0+1); yy += max(1, (y1-y0)/4) {
				for xx := x0; xx < max(x1, x0+1); xx += max(1, (x1-x0)/4) {
					cr, cg, cb, _ := img.At(xx, yy).RGBA()
					r, g, bl, cnt = r+cr>>8, g+cg>>8, bl+cb>>8, cnt+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{R: uint8(r / cnt), G: uint8(g / cnt), B: uint8(bl / cnt), A: 255})
		}
	}
	return out
}

// dominantCoverColor returns the most vivid color that covers much of img:
// the hue that its saturated pixels share most, at their mean
// (exact port of mygo-music/internal/app/artwork.go dominantColor).
func dominantCoverColor(img image.Image) coverRGB {
	small := shrinkCover(img, 24)
	const buckets = 18
	var weight [buckets]float64
	var sum [buckets][3]float64
	var gray [3]float64
	for i := 0; i < len(small.Pix); i += 4 {
		r, g, b := float64(small.Pix[i])/255, float64(small.Pix[i+1])/255, float64(small.Pix[i+2])/255
		h, s, v := rgbToHSV(r, g, b)
		gray[0], gray[1], gray[2] = gray[0]+r, gray[1]+g, gray[2]+b
		w := s * s * v
		if s < 0.15 || v < 0.15 {
			continue
		}
		k := int(h/360*buckets) % buckets
		weight[k] += w
		sum[k][0], sum[k][1], sum[k][2] = sum[k][0]+r*w, sum[k][1]+g*w, sum[k][2]+b*w
	}
	best := 0
	for k := range weight {
		if weight[k] > weight[best] {
			best = k
		}
	}
	if weight[best] < 2 {
		n := float64(len(small.Pix) / 4)
		return coverRGB{
			R: uint8(gray[0] / n * 255),
			G: uint8(gray[1] / n * 255),
			B: uint8(gray[2] / n * 255),
		}
	}
	w := weight[best]
	return coverRGB{
		R: uint8(sum[best][0] / w * 255),
		G: uint8(sum[best][1] / w * 255),
		B: uint8(sum[best][2] / w * 255),
	}
}

func rgbToHSV(r, g, b float64) (h, s, v float64) {
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	v = mx
	if mx == 0 {
		return 0, 0, 0
	}
	d := mx - mn
	s = d / mx
	switch {
	case d == 0:
		h = 0
	case mx == r:
		h = math.Mod((g-b)/d, 6) * 60
	case mx == g:
		h = ((b-r)/d + 2) * 60
	default:
		h = ((r-g)/d + 4) * 60
	}
	if h < 0 {
		h += 360
	}
	return h, s, v
}
