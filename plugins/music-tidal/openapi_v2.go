package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const (
	defaultTidalLoginBase   = "https://login.tidal.com"
	defaultTidalOpenAPIBase = "https://openapi.tidal.com/v2"
	defaultTidalRedirectURI = "http://127.0.0.1:8686/tidal/callback"
	defaultTidalOAuthScopes = "user.read collection.read collection.write playlists.read playlists.write recommendations.read search.read"
	tidalLikedCacheTTL      = 60 * time.Second
)

type tidalPKCEState struct {
	Verifier     string `json:"verifier"`
	RedirectURI  string `json:"redirect_uri"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	Scopes       string `json:"scopes,omitempty"`
}

type tidalTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
	User         struct {
		UserID      int64  `json:"userId"`
		Username    string `json:"username"`
		CountryCode string `json:"countryCode"`
	} `json:"user"`
}

type cachedLikedSet struct {
	ids map[string]bool
	at  time.Time
}

func generatePKCE() (verifier, challenge string, err error) {
	buf := make([]byte, 48)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func extractAuthCode(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") || strings.Contains(s, "code=") {
		if u, err := url.Parse(s); err == nil {
			if c := strings.TrimSpace(u.Query().Get("code")); c != "" {
				return c
			}
		}
		if idx := strings.Index(s, "code="); idx >= 0 {
			rest := s[idx+5:]
			if amp := strings.IndexByte(rest, '&'); amp >= 0 {
				rest = rest[:amp]
			}
			if decoded, err := url.QueryUnescape(rest); err == nil && strings.TrimSpace(decoded) != "" {
				return strings.TrimSpace(decoded)
			}
		}
	}
	return s
}

func (p *plugin) useOpenAPI(cred tidalCredential, hasCred bool) bool {
	mode := strings.ToLower(strings.TrimSpace(p.config().APIMode))
	switch mode {
	case "openapi":
		return true
	case "legacy":
		return false
	default:
		if hasCred {
			return strings.EqualFold(strings.TrimSpace(cred.Mode), "openapi")
		}
		// Unauthenticated: use OpenAPI v2 Client Credentials whenever client_id + client_secret exist.
		cid, csec := p.oauthClient()
		return cid != "" && csec != ""
	}
}

func (p *plugin) oaScopes() string {
	if s := strings.TrimSpace(p.config().OAuthScopes); s != "" {
		return s
	}
	return defaultTidalOAuthScopes
}

func (p *plugin) oaRedirectURI() string {
	if u := strings.TrimSpace(p.config().RedirectURI); u != "" {
		return u
	}
	return defaultTidalRedirectURI
}

func (p *plugin) exchangeTokenForm(ctx context.Context, form url.Values, basicUser, basicPass string) (*tidalTokenResponse, error) {
	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fctx, http.MethodPost, p.authBase+"/v1/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if basicUser != "" {
		req.SetBasicAuth(basicUser, basicPass)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	var out tidalTokenResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("tidal token decode (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || out.Error != "" {
		msg := out.ErrorDesc
		if msg == "" {
			msg = out.Error
		}
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("tidal token error: %s", msg)
	}
	if out.AccessToken == "" {
		return nil, fmt.Errorf("tidal token response missing access_token")
	}
	return &out, nil
}

func (p *plugin) oaAppAccessToken(ctx context.Context) (string, error) {
	cid, csec := p.oauthClient()
	if cid == "" || csec == "" {
		return "", nil
	}
	p.appTokMu.Lock()
	if p.appToken != "" && time.Now().Before(p.appExpiry) {
		tok := p.appToken
		p.appTokMu.Unlock()
		return tok, nil
	}
	p.appTokMu.Unlock()

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	tokResp, err := p.exchangeTokenForm(ctx, form, cid, csec)
	if err != nil {
		return "", err
	}
	exp := time.Duration(max(tokResp.ExpiresIn-60, 60)) * time.Second
	p.appTokMu.Lock()
	p.appToken = tokResp.AccessToken
	p.appExpiry = time.Now().Add(exp)
	p.appTokMu.Unlock()
	return tokResp.AccessToken, nil
}

func (p *plugin) oaRefreshCred(ctx context.Context, cred tidalCredential) (tidalCredential, error) {
	if strings.TrimSpace(cred.RefreshToken) == "" {
		return cred, fmt.Errorf("no refresh token available")
	}
	cid, csec := strings.TrimSpace(cred.ClientID), strings.TrimSpace(cred.ClientSecret)
	if cid == "" {
		cid, csec = p.oauthClient()
	}
	if cid == "" {
		return cred, fmt.Errorf("TIDAL client_id is required to refresh tokens")
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", cred.RefreshToken)
	form.Set("client_id", cid)
	if csec != "" {
		form.Set("client_secret", csec)
	}
	tok, err := p.exchangeTokenForm(ctx, form, "", "")
	if err != nil {
		return cred, err
	}
	next := cred
	next.Mode = "openapi"
	next.AccessToken = tok.AccessToken
	if tok.RefreshToken != "" {
		next.RefreshToken = tok.RefreshToken
	}
	if tok.Scope != "" {
		next.Scope = tok.Scope
	}
	if tok.ExpiresIn > 0 {
		next.ExpiresAt = time.Now().Unix() + tok.ExpiresIn
	}
	next.ClientID = cid
	if csec != "" {
		next.ClientSecret = csec
	}
	return next, nil
}

func (p *plugin) oaResolveToken(ctx context.Context, requireUser bool) (token string, cred tidalCredential, isUser bool, err error) {
	if c, ok := p.resolvedCred(ctx); ok {
		if c.ExpiresAt > 0 && time.Now().Unix() >= c.ExpiresAt-60 && c.RefreshToken != "" {
			if next, rerr := p.oaRefreshCred(ctx, c); rerr == nil {
				c = next
			}
		}
		return c.AccessToken, c, true, nil
	}
	if requireUser {
		return "", tidalCredential{}, false, connect.NewError(connect.CodeUnauthenticated, "TIDAL account is not linked")
	}
	appTok, err := p.oaAppAccessToken(ctx)
	if err != nil {
		return "", tidalCredential{}, false, err
	}
	return appTok, tidalCredential{CountryCode: p.config().CountryCode, Mode: "openapi"}, false, nil
}

// ============================================================================
// JSON:API Wire Model & Helpers (openapi.tidal.com/v2)
// ============================================================================

type oaRef struct {
	ID   string          `json:"id"`
	Type string          `json:"type"`
	Meta json.RawMessage `json:"meta,omitempty"`
}

type oaRel struct {
	Data json.RawMessage `json:"data"`
}

func (r oaRel) refs() []oaRef {
	raw := bytes.TrimSpace(r.Data)
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if raw[0] == '[' {
		var list []oaRef
		if json.Unmarshal(raw, &list) == nil {
			return list
		}
		return nil
	}
	var one oaRef
	if json.Unmarshal(raw, &one) == nil && one.ID != "" {
		return []oaRef{one}
	}
	return nil
}

type oaResource struct {
	ID            string           `json:"id"`
	Type          string           `json:"type"`
	Attributes    json.RawMessage  `json:"attributes"`
	Relationships map[string]oaRel `json:"relationships"`
}

type oaLinks struct {
	Self string `json:"self"`
	Next string `json:"next"`
}

type oaDoc struct {
	Data     json.RawMessage `json:"data"`
	Included []oaResource    `json:"included"`
	Links    oaLinks         `json:"links"`
}

func (d *oaDoc) single() (*oaResource, bool) {
	raw := bytes.TrimSpace(d.Data)
	if len(raw) == 0 || raw[0] != '{' {
		return nil, false
	}
	var res oaResource
	if err := json.Unmarshal(raw, &res); err != nil || res.ID == "" {
		return nil, false
	}
	return &res, true
}

func (d *oaDoc) list() []oaResource {
	raw := bytes.TrimSpace(d.Data)
	if len(raw) == 0 || raw[0] != '[' {
		return nil
	}
	var list []oaResource
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	return list
}

func (d *oaDoc) refs() []oaRef {
	raw := bytes.TrimSpace(d.Data)
	if len(raw) == 0 || raw[0] != '[' {
		return nil
	}
	var list []oaRef
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	return list
}

type oaStore struct {
	byKey map[string]oaResource
}

func newOAStore(docs ...*oaDoc) *oaStore {
	s := &oaStore{byKey: map[string]oaResource{}}
	for _, doc := range docs {
		s.addDoc(doc)
	}
	return s
}

func (s *oaStore) add(r oaResource) {
	if r.Type == "" || r.ID == "" {
		return
	}
	k := r.Type + "\x00" + r.ID
	// Preserve richer object (with attributes/relationships) when merging.
	if prev, ok := s.byKey[k]; ok {
		if len(r.Attributes) == 0 {
			r.Attributes = prev.Attributes
		}
		if len(r.Relationships) == 0 {
			r.Relationships = prev.Relationships
		} else if len(prev.Relationships) > 0 {
			merged := make(map[string]oaRel, len(prev.Relationships)+len(r.Relationships))
			for rk, rv := range prev.Relationships {
				merged[rk] = rv
			}
			for rk, rv := range r.Relationships {
				if len(bytes.TrimSpace(rv.Data)) > 0 {
					merged[rk] = rv
				}
			}
			r.Relationships = merged
		}
	}
	s.byKey[k] = r
}

func (s *oaStore) addDoc(doc *oaDoc) {
	if doc == nil {
		return
	}
	for _, inc := range doc.Included {
		s.add(inc)
	}
	if one, ok := doc.single(); ok && len(one.Attributes) > 0 {
		s.add(*one)
	}
	for _, item := range doc.list() {
		if len(item.Attributes) > 0 || len(item.Relationships) > 0 {
			s.add(item)
		}
	}
}

func (s *oaStore) get(typ, id string) (oaResource, bool) {
	r, ok := s.byKey[typ+"\x00"+id]
	return r, ok
}

// parseISO8601DurationMs converts ISO 8601 durations such as "PT3M45S",
// "PT1H2M3.5S", or "PT42S" into milliseconds.
func parseISO8601DurationMs(raw string) int64 {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if !strings.HasPrefix(s, "PT") {
		return 0
	}
	s = s[2:]
	var totalSec float64
	var num strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= '0' && ch <= '9') || ch == '.' {
			num.WriteByte(ch)
			continue
		}
		if num.Len() == 0 {
			continue
		}
		val, err := strconv.ParseFloat(num.String(), 64)
		num.Reset()
		if err != nil {
			continue
		}
		switch ch {
		case 'H':
			totalSec += val * 3600
		case 'M':
			totalSec += val * 60
		case 'S':
			totalSec += val
		}
	}
	if totalSec <= 0 {
		return 0
	}
	return int64(totalSec * 1000)
}

type oaArtworkAttrs struct {
	MediaType string `json:"mediaType"`
	Files     []struct {
		Href string `json:"href"`
		Meta struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"meta"`
	} `json:"files"`
}

func (s *oaStore) artworkURL(refs []oaRef, targetWidth int) string {
	if targetWidth <= 0 {
		targetWidth = 640
	}
	for _, ref := range refs {
		res, ok := s.get("artworks", ref.ID)
		if !ok {
			continue
		}
		var attr oaArtworkAttrs
		if json.Unmarshal(res.Attributes, &attr) != nil || len(attr.Files) == 0 {
			continue
		}
		if attr.MediaType != "" && !strings.EqualFold(attr.MediaType, "IMAGE") {
			continue
		}
		bestHref := ""
		bestDiff := 1 << 30
		largestHref := ""
		largestW := 0
		for _, f := range attr.Files {
			u := strings.TrimSpace(f.Href)
			if u == "" {
				continue
			}
			w := f.Meta.Width
			if w >= largestW {
				largestW = w
				largestHref = u
			}
			if w >= targetWidth {
				diff := w - targetWidth
				if diff < bestDiff {
					bestDiff = diff
					bestHref = u
				}
			}
		}
		if bestHref != "" {
			return bestHref
		}
		if largestHref != "" {
			return largestHref
		}
	}
	return ""
}

type oaArtistAttrs struct {
	Name string `json:"name"`
}

func (s *oaStore) artistToProto(id string) *pluginv1.MusicArtistRef {
	res, ok := s.get("artists", id)
	if !ok {
		return nil
	}
	var attr oaArtistAttrs
	_ = json.Unmarshal(res.Attributes, &attr)
	name := strings.TrimSpace(attr.Name)
	if name == "" {
		return nil
	}
	img := s.artworkURL(res.Relationships["profileArt"].refs(), 750)
	return pluginv1.MusicArtistRef_builder{
		Id:       proto.String(res.ID),
		Name:     proto.String(name),
		ImageUrl: proto.String(img),
	}.Build()
}

type oaAlbumAttrs struct {
	Title              string   `json:"title"`
	Version            string   `json:"version"`
	ReleaseDate        string   `json:"releaseDate"`
	NumberOfItems      int32    `json:"numberOfItems"`
	NumberOfTrackItems int32    `json:"numberOfTrackItems"`
	MediaTags          []string `json:"mediaTags"`
}

func (s *oaStore) albumToProto(id string) *pluginv1.MusicAlbumRef {
	res, ok := s.get("albums", id)
	if !ok {
		return nil
	}
	var attr oaAlbumAttrs
	_ = json.Unmarshal(res.Attributes, &attr)
	title := strings.TrimSpace(attr.Title)
	if title == "" {
		return nil
	}
	if v := strings.TrimSpace(attr.Version); v != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(v)) {
		title = title + " (" + v + ")"
	}
	var artists []*pluginv1.MusicArtistRef
	for _, ref := range res.Relationships["artists"].refs() {
		if ar := s.artistToProto(ref.ID); ar != nil {
			artists = append(artists, ar)
		}
	}
	count := attr.NumberOfTrackItems
	if count <= 0 {
		count = attr.NumberOfItems
	}
	return pluginv1.MusicAlbumRef_builder{
		Id:         proto.String(res.ID),
		Name:       proto.String(title),
		ImageUrl:   proto.String(s.artworkURL(res.Relationships["coverArt"].refs(), 640)),
		Artists:    artists,
		Released:   proto.String(attr.ReleaseDate),
		TrackCount: proto.Int32(count),
	}.Build()
}

type oaTrackAttrs struct {
	Title        string   `json:"title"`
	Version      string   `json:"version"`
	Duration     string   `json:"duration"`
	ISRC         string   `json:"isrc"`
	MediaTags    []string `json:"mediaTags"`
	Availability []string `json:"availability"`
}

func mediaTagsQualityHint(tags []string) string {
	best := "standard"
	for _, t := range tags {
		switch strings.ToUpper(strings.TrimSpace(t)) {
		case "HIRES_LOSSLESS", "HI_RES_LOSSLESS", "DOLBY_ATMOS":
			return "hires"
		case "LOSSLESS":
			best = "lossless"
		case "HIGH":
			if best == "standard" {
				best = "high"
			}
		}
	}
	return best
}

func (s *oaStore) trackToProto(id string, fallbackAlbum *pluginv1.MusicAlbumRef) *pluginv1.MusicTrack {
	res, ok := s.get("tracks", id)
	if !ok {
		return nil
	}
	var attr oaTrackAttrs
	_ = json.Unmarshal(res.Attributes, &attr)
	title := strings.TrimSpace(attr.Title)
	if title == "" {
		return nil
	}
	if v := strings.TrimSpace(attr.Version); v != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(v)) {
		title = title + " (" + v + ")"
	}
	var artists []*pluginv1.MusicArtistRef
	for _, ref := range res.Relationships["artists"].refs() {
		if ar := s.artistToProto(ref.ID); ar != nil {
			artists = append(artists, ar)
		}
	}
	var alb *pluginv1.MusicAlbumRef
	for _, ref := range res.Relationships["albums"].refs() {
		if a := s.albumToProto(ref.ID); a != nil {
			alb = a
			break
		}
	}
	if alb == nil {
		alb = fallbackAlbum
	}
	cover := ""
	var year int32
	if alb != nil {
		cover = alb.GetImageUrl()
		year = parseYear(alb.GetReleased())
	}
	unavail := false
	if len(attr.Availability) > 0 {
		streamable := false
		for _, av := range attr.Availability {
			if strings.EqualFold(av, "STREAM") {
				streamable = true
				break
			}
		}
		unavail = !streamable
	}
	return pluginv1.MusicTrack_builder{
		Id:          proto.String(res.ID),
		Title:       proto.String(title),
		Artists:     artists,
		Album:       alb,
		DurationMs:  proto.Int64(parseISO8601DurationMs(attr.Duration)),
		CoverUrl:    proto.String(cover),
		Year:        proto.Int32(year),
		Unavailable: proto.Bool(unavail),
		QualityHint: proto.String(mediaTagsQualityHint(attr.MediaTags)),
	}.Build()
}

type oaPlaylistAttrs struct {
	Name               string `json:"name"`
	Description        string `json:"description"`
	NumberOfItems      int32  `json:"numberOfItems"`
	NumberOfTrackItems int32  `json:"numberOfTrackItems"`
	PlaylistType       string `json:"playlistType"`
}

func (s *oaStore) playlistToProto(id, myUserID string) *pluginv1.MusicPlaylistRef {
	res, ok := s.get("playlists", id)
	if !ok {
		return nil
	}
	var attr oaPlaylistAttrs
	_ = json.Unmarshal(res.Attributes, &attr)
	name := strings.TrimSpace(attr.Name)
	if name == "" {
		return nil
	}
	owner := "TIDAL"
	mine := false
	for _, ref := range res.Relationships["owners"].refs() {
		if myUserID != "" && ref.ID == myUserID {
			mine = true
		}
		if u, ok := s.get("users", ref.ID); ok {
			var uattr oaUserAttrs
			if json.Unmarshal(u.Attributes, &uattr) == nil && uattr.displayName() != "" {
				owner = uattr.displayName()
			}
		}
	}
	count := attr.NumberOfTrackItems
	if count <= 0 {
		count = attr.NumberOfItems
	}
	return pluginv1.MusicPlaylistRef_builder{
		Id:          proto.String(res.ID),
		Name:        proto.String(name),
		Description: proto.String(strings.TrimSpace(attr.Description)),
		ImageUrl:    proto.String(s.artworkURL(res.Relationships["coverArt"].refs(), 640)),
		Owner:       proto.String(owner),
		TrackCount:  proto.Int32(count),
		Mine:        proto.Bool(mine),
	}.Build()
}

type oaUserAttrs struct {
	Username            string `json:"username"`
	FirstName           string `json:"firstName"`
	LastName            string `json:"lastName"`
	Country             string `json:"country"`
	Email               string `json:"email"`
	DeveloperAccessTier string `json:"developerAccessTier"`
}

func (u oaUserAttrs) displayName() string {
	full := strings.TrimSpace(strings.TrimSpace(u.FirstName) + " " + strings.TrimSpace(u.LastName))
	if full != "" {
		return full
	}
	if strings.TrimSpace(u.Username) != "" {
		return strings.TrimSpace(u.Username)
	}
	if strings.TrimSpace(u.Email) != "" {
		return strings.TrimSpace(u.Email)
	}
	return ""
}

// ============================================================================
// OpenAPI v2 HTTP Client & Batch Hydration
// ============================================================================

func (p *plugin) oaDo(ctx context.Context, method, path string, body any, requireUser bool, out *oaDoc) (int, error) {
	tok, cred, isUser, err := p.oaResolveToken(ctx, requireUser)
	if err != nil {
		return 0, err
	}
	if tok == "" {
		return 0, connect.NewError(connect.CodeUnauthenticated, "TIDAL OpenAPI credentials not configured")
	}
	var payload []byte
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return 0, err
		}
	}
	doOnce := func(bearer string) (int, []byte, error) {
		fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		var rdr io.Reader
		if len(payload) > 0 {
			rdr = bytes.NewReader(payload)
		}
		target := path
		if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
			if strings.HasSuffix(p.openAPIBase, "/v2") && strings.HasPrefix(target, "/v2/") {
				target = strings.TrimPrefix(target, "/v2")
			}
			target = p.openAPIBase + target
		}
		req, err := http.NewRequestWithContext(fctx, method, target, rdr)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Accept", "application/vnd.api+json")
		if len(payload) > 0 {
			req.Header.Set("Content-Type", "application/vnd.api+json")
		}
		resp, err := p.client().Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent {
			return resp.StatusCode, nil, nil
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return resp.StatusCode, raw, rerr
	}

	status, raw, err := doOnce(tok)
	if err != nil {
		return 0, err
	}
	if status == http.StatusUnauthorized && isUser && cred.RefreshToken != "" {
		if next, rerr := p.oaRefreshCred(ctx, cred); rerr == nil {
			status, raw, err = doOnce(next.AccessToken)
			if err != nil {
				return 0, err
			}
		}
	}
	if status == http.StatusUnauthorized {
		return status, connect.NewError(connect.CodeUnauthenticated, "TIDAL authentication expired")
	}
	if status < 200 || status >= 300 {
		return status, fmt.Errorf("tidal openapi %s %s HTTP %d: %s", method, path, status, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return status, err
		}
	}
	return status, nil
}

func (p *plugin) oaFetchMe(ctx context.Context, accessToken string) (id string, attr oaUserAttrs, status int, err error) {
	fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, p.openAPIBase+"/users/me", nil)
	if err != nil {
		return "", attr, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.api+json")
	resp, err := p.client().Do(req)
	if err != nil {
		return "", attr, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode != http.StatusOK {
		return "", attr, resp.StatusCode, fmt.Errorf("tidal /users/me HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var doc oaDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", attr, resp.StatusCode, err
	}
	res, ok := doc.single()
	if !ok {
		return "", attr, resp.StatusCode, fmt.Errorf("tidal /users/me missing data")
	}
	_ = json.Unmarshal(res.Attributes, &attr)
	return res.ID, attr, resp.StatusCode, nil
}

// oaHydrateRefs fetches missing related albums/artists/artworks in up to 20-ID
// batches so tracks, albums, artists, and playlists always carry names and covers
// even when an endpoint only expands 1-hop includes.
func (p *plugin) oaHydrateRefs(ctx context.Context, st *oaStore, cc string, trackIDs, albumIDs, artistIDs, playlistIDs []string) {
	if cc == "" {
		cc = "US"
	}
	// Step 1: Hydrate tracks that are missing artist or album links.
	var needTracks []string
	seen := map[string]bool{}
	for _, id := range trackIDs {
		if id == "" || seen[id] {
			continue
		}
		res, ok := st.get("tracks", id)
		if !ok || (len(res.Relationships["artists"].refs()) == 0 && len(res.Relationships["albums"].refs()) == 0) {
			seen[id] = true
			needTracks = append(needTracks, id)
		}
	}
	if len(needTracks) > 0 {
		if len(needTracks) > 20 {
			needTracks = needTracks[:20]
		}
		var doc oaDoc
		path := "/tracks?countryCode=" + url.QueryEscape(cc) + "&include=artists,albums&filter[id]=" + url.QueryEscape(strings.Join(needTracks, ","))
		if _, err := p.oaDo(ctx, http.MethodGet, path, nil, false, &doc); err == nil {
			st.addDoc(&doc)
		}
	}

	// Step 2: Collect albums missing from store or missing coverArt artwork objects.
	needAlbums := make([]string, 0)
	seenAlb := map[string]bool{}
	addAlbIfMissing := func(id string) {
		if id == "" || seenAlb[id] {
			return
		}
		res, ok := st.get("albums", id)
		if !ok || st.artworkURL(res.Relationships["coverArt"].refs(), 640) == "" {
			seenAlb[id] = true
			needAlbums = append(needAlbums, id)
		}
	}
	for _, id := range albumIDs {
		addAlbIfMissing(id)
	}
	for _, tid := range trackIDs {
		if tr, ok := st.get("tracks", tid); ok {
			for _, ref := range tr.Relationships["albums"].refs() {
				addAlbIfMissing(ref.ID)
			}
		}
	}

	// Collect artists missing from store or missing profileArt artwork.
	needArtists := make([]string, 0)
	seenArt := map[string]bool{}
	addArtIfMissing := func(id string, wantArt bool) {
		if id == "" || seenArt[id] {
			return
		}
		res, ok := st.get("artists", id)
		if !ok || (wantArt && st.artworkURL(res.Relationships["profileArt"].refs(), 750) == "") {
			seenArt[id] = true
			needArtists = append(needArtists, id)
		}
	}
	for _, id := range artistIDs {
		addArtIfMissing(id, true)
	}
	for _, tid := range trackIDs {
		if tr, ok := st.get("tracks", tid); ok {
			for _, ref := range tr.Relationships["artists"].refs() {
				addArtIfMissing(ref.ID, false)
			}
		}
	}

	// Collect playlists missing coverArt artwork objects.
	needPlaylists := make([]string, 0)
	seenPl := map[string]bool{}
	for _, id := range playlistIDs {
		if id == "" || seenPl[id] {
			continue
		}
		res, ok := st.get("playlists", id)
		if !ok || st.artworkURL(res.Relationships["coverArt"].refs(), 640) == "" {
			seenPl[id] = true
			needPlaylists = append(needPlaylists, id)
		}
	}

	var wg sync.WaitGroup
	if len(needAlbums) > 0 {
		if len(needAlbums) > 20 {
			needAlbums = needAlbums[:20]
		}
		wg.Add(1)
		go func(ids []string) {
			defer wg.Done()
			var doc oaDoc
			path := "/albums?countryCode=" + url.QueryEscape(cc) + "&include=coverArt,artists&filter[id]=" + url.QueryEscape(strings.Join(ids, ","))
			if _, err := p.oaDo(ctx, http.MethodGet, path, nil, false, &doc); err == nil {
				st.addDoc(&doc)
			}
		}(needAlbums)
	}
	if len(needArtists) > 0 {
		if len(needArtists) > 20 {
			needArtists = needArtists[:20]
		}
		wg.Add(1)
		go func(ids []string) {
			defer wg.Done()
			var doc oaDoc
			path := "/artists?countryCode=" + url.QueryEscape(cc) + "&include=profileArt&filter[id]=" + url.QueryEscape(strings.Join(ids, ","))
			if _, err := p.oaDo(ctx, http.MethodGet, path, nil, false, &doc); err == nil {
				st.addDoc(&doc)
			}
		}(needArtists)
	}
	if len(needPlaylists) > 0 {
		if len(needPlaylists) > 20 {
			needPlaylists = needPlaylists[:20]
		}
		wg.Add(1)
		go func(ids []string) {
			defer wg.Done()
			var doc oaDoc
			path := "/playlists?countryCode=" + url.QueryEscape(cc) + "&include=coverArt&filter[id]=" + url.QueryEscape(strings.Join(ids, ","))
			if _, err := p.oaDo(ctx, http.MethodGet, path, nil, false, &doc); err == nil {
				st.addDoc(&doc)
			}
		}(needPlaylists)
	}
	wg.Wait()
}

// ============================================================================
// OpenAPI v2 MusicPlatformService & Discovery Implementations
// ============================================================================

func (p *plugin) oaCountry(cred tidalCredential) string {
	if cc := strings.ToUpper(strings.TrimSpace(cred.CountryCode)); cc != "" {
		return cc
	}
	if cc := strings.ToUpper(strings.TrimSpace(p.config().CountryCode)); cc != "" {
		return cc
	}
	return "US"
}

func (p *plugin) oaLocale(lang string) string {
	if isChinese(lang) {
		return "zh-CN"
	}
	return "en-US"
}

func (p *plugin) oaGetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	tok, cred, isUser, err := p.oaResolveToken(ctx, false)
	if err != nil || tok == "" || !isUser {
		return &pluginv1.GetMusicHomeResponse{}, nil
	}
	zh := isChinese(req.GetLanguage())
	cc := p.oaCountry(cred)
	loc := p.oaLocale(req.GetLanguage())
	cacheKey := "oa\x00" + cred.UserID + "\x00" + cc + "\x00" + strconv.FormatBool(zh)
	p.cacheMu.Lock()
	if c, hit := p.homeCache[cacheKey]; hit && time.Since(c.at) < tidalHomeCacheTTL {
		p.cacheMu.Unlock()
		return pluginv1.GetMusicHomeResponse_builder{Sections: c.sections}.Build(), nil
	}
	p.cacheMu.Unlock()

	var (
		wg          sync.WaitGroup
		dailyDoc    oaDoc
		discDoc     oaDoc
		newRelDoc   oaDoc
		savedPlsDoc oaDoc
		likedTrDoc  oaDoc
	)
	wg.Add(5)
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, "/userDailyMixes/me?include=items,items.coverArt&locale="+url.QueryEscape(loc), nil, true, &dailyDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, "/userDiscoveryMixes/me?include=items,items.coverArt&locale="+url.QueryEscape(loc), nil, true, &discDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, "/userNewReleaseMixes/me?include=items,items.coverArt&locale="+url.QueryEscape(loc), nil, true, &newRelDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, "/userCollectionPlaylists/me/relationships/items?collectionView=FLAT&sort=-addedAt&include=items,items.coverArt", nil, true, &savedPlsDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, "/userCollectionTracks/me/relationships/items?sort=-addedAt&include=items,items.artists,items.albums", nil, true, &likedTrDoc)
	}()
	wg.Wait()

	st := newOAStore(&dailyDoc, &discDoc, &newRelDoc, &savedPlsDoc, &likedTrDoc)

	mixIDs := make([]string, 0)
	seenMix := map[string]bool{}
	collectMix := func(doc *oaDoc) {
		if res, ok := doc.single(); ok {
			for _, ref := range res.Relationships["items"].refs() {
				if ref.Type == "playlists" && ref.ID != "" && !seenMix[ref.ID] {
					seenMix[ref.ID] = true
					mixIDs = append(mixIDs, ref.ID)
				}
			}
		}
	}
	collectMix(&dailyDoc)
	collectMix(&discDoc)
	collectMix(&newRelDoc)

	savedPlIDs := make([]string, 0)
	for _, ref := range savedPlsDoc.refs() {
		if ref.Type == "playlists" && ref.ID != "" && !seenMix[ref.ID] {
			savedPlIDs = append(savedPlIDs, ref.ID)
		}
	}
	if len(savedPlIDs) > 16 {
		savedPlIDs = savedPlIDs[:16]
	}

	likedTrIDs := make([]string, 0)
	for _, ref := range likedTrDoc.refs() {
		if ref.Type == "tracks" && ref.ID != "" {
			likedTrIDs = append(likedTrIDs, ref.ID)
		}
	}
	if len(likedTrIDs) > 20 {
		likedTrIDs = likedTrIDs[:20]
	}

	allPlIDs := append(append([]string(nil), mixIDs...), savedPlIDs...)
	p.oaHydrateRefs(ctx, st, cc, likedTrIDs, nil, nil, allPlIDs)

	var sections []*pluginv1.MusicSection
	if len(mixIDs) > 0 {
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(mixIDs))
		for _, id := range mixIDs {
			if pl := st.playlistToProto(id, cred.UserID); pl != nil {
				pls = append(pls, pl)
			}
		}
		if len(pls) > 0 {
			title := "TIDAL For You & Mixes"
			if zh {
				title = "TIDAL 每日推荐与歌单"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:        proto.String("tidal_mixes"),
				Title:     proto.String(title),
				Kind:      proto.String("playlists"),
				Playlists: pls,
			}.Build())
		}
	}
	if len(savedPlIDs) > 0 {
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(savedPlIDs))
		for _, id := range savedPlIDs {
			if pl := st.playlistToProto(id, cred.UserID); pl != nil {
				pls = append(pls, pl)
			}
		}
		if len(pls) > 0 {
			title := "Your TIDAL Playlists"
			if zh {
				title = "TIDAL 我的歌单"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:        proto.String("tidal_playlists"),
				Title:     proto.String(title),
				Kind:      proto.String("playlists"),
				Playlists: pls,
			}.Build())
		}
	}
	if len(likedTrIDs) > 0 {
		tracks := make([]*pluginv1.MusicTrack, 0, len(likedTrIDs))
		for _, id := range likedTrIDs {
			if tr := st.trackToProto(id, nil); tr != nil {
				tr.SetLiked(true)
				tracks = append(tracks, tr)
			}
		}
		if len(tracks) > 0 {
			title := "TIDAL Recently Liked"
			if zh {
				title = "TIDAL 最近收藏单曲"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:     proto.String("tidal_liked_tracks"),
				Title:  proto.String(title),
				Kind:   proto.String("tracks"),
				Tracks: tracks,
			}.Build())
		}
	}
	if len(sections) > 0 {
		p.cacheMu.Lock()
		p.homeCache[cacheKey] = cachedHome{sections: sections, at: time.Now()}
		p.cacheMu.Unlock()
	}
	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) oaSearchMusicPlatform(ctx context.Context, req *pluginv1.SearchMusicPlatformRequest) (*pluginv1.SearchMusicPlatformResponse, error) {
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	tok, cred, _, err := p.oaResolveToken(ctx, false)
	if err != nil || tok == "" {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	cc := p.oaCountry(cred)
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	var inc []string
	switch strings.ToLower(strings.TrimSpace(req.GetKind())) {
	case "tracks":
		inc = []string{"tracks"}
	case "albums":
		inc = []string{"albums"}
	case "artists":
		inc = []string{"artists"}
	case "playlists":
		inc = []string{"playlists"}
	default:
		inc = []string{"tracks", "albums", "artists", "playlists"}
	}
	var doc oaDoc
	path := fmt.Sprintf("/searchResults?filter[query]=%s&countryCode=%s&include=%s",
		url.QueryEscape(q), url.QueryEscape(cc), url.QueryEscape(strings.Join(inc, ",")))
	if _, err := p.oaDo(ctx, http.MethodGet, path, nil, false, &doc); err != nil {
		return nil, err
	}
	st := newOAStore(&doc)

	var sr *oaResource
	if list := doc.list(); len(list) > 0 {
		sr = &list[0]
	} else if one, ok := doc.single(); ok {
		sr = one
	}
	if sr == nil {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}

	collectIDs := func(relName string) []string {
		refs := sr.Relationships[relName].refs()
		out := make([]string, 0, min(len(refs), limit))
		for _, r := range refs {
			if r.ID != "" {
				out = append(out, r.ID)
				if len(out) >= limit {
					break
				}
			}
		}
		return out
	}
	trIDs := collectIDs("tracks")
	albIDs := collectIDs("albums")
	artIDs := collectIDs("artists")
	plIDs := collectIDs("playlists")

	p.oaHydrateRefs(ctx, st, cc, trIDs, albIDs, artIDs, plIDs)

	b := pluginv1.SearchMusicPlatformResponse_builder{}
	for _, id := range trIDs {
		if tr := st.trackToProto(id, nil); tr != nil {
			b.Tracks = append(b.Tracks, tr)
		}
	}
	for _, id := range albIDs {
		if a := st.albumToProto(id); a != nil {
			b.Albums = append(b.Albums, a)
		}
	}
	for _, id := range artIDs {
		if a := st.artistToProto(id); a != nil {
			b.Artists = append(b.Artists, a)
		}
	}
	for _, id := range plIDs {
		if pl := st.playlistToProto(id, cred.UserID); pl != nil {
			b.Playlists = append(b.Playlists, pl)
		}
	}
	return b.Build(), nil
}

func (p *plugin) oaGetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	id := strings.TrimSpace(req.GetAlbumId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "album_id is required")
	}
	_, cred, _, err := p.oaResolveToken(ctx, false)
	if err != nil {
		return nil, err
	}
	cc := p.oaCountry(cred)
	var (
		wg       sync.WaitGroup
		albDoc   oaDoc
		itemsDoc oaDoc
		albErr   error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, albErr = p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/albums/%s?countryCode=%s&include=artists,coverArt,items", url.PathEscape(id), url.QueryEscape(cc)), nil, false, &albDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/albums/%s/relationships/items?countryCode=%s&include=items,items.artists", url.PathEscape(id), url.QueryEscape(cc)), nil, false, &itemsDoc)
	}()
	wg.Wait()
	if albErr != nil {
		return nil, albErr
	}

	st := newOAStore(&albDoc, &itemsDoc)
	var trIDs []string
	for _, ref := range itemsDoc.refs() {
		if ref.Type == "tracks" && ref.ID != "" {
			trIDs = append(trIDs, ref.ID)
		}
	}
	if len(trIDs) == 0 {
		if res, ok := albDoc.single(); ok {
			for _, ref := range res.Relationships["items"].refs() {
				if ref.Type == "tracks" && ref.ID != "" {
					trIDs = append(trIDs, ref.ID)
				}
			}
		}
	}
	p.oaHydrateRefs(ctx, st, cc, trIDs, []string{id}, nil, nil)
	alb := st.albumToProto(id)
	outTracks := make([]*pluginv1.MusicTrack, 0, len(trIDs))
	for _, tid := range trIDs {
		if tr := st.trackToProto(tid, alb); tr != nil {
			outTracks = append(outTracks, tr)
		}
	}
	return pluginv1.GetMusicAlbumResponse_builder{
		Album:  alb,
		Tracks: outTracks,
	}.Build(), nil
}

func (p *plugin) oaGetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	id := strings.TrimSpace(req.GetArtistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "artist_id is required")
	}
	_, cred, _, err := p.oaResolveToken(ctx, false)
	if err != nil {
		return nil, err
	}
	cc := p.oaCountry(cred)
	var (
		wg        sync.WaitGroup
		artDoc    oaDoc
		tracksDoc oaDoc
		albumsDoc oaDoc
		artErr    error
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		_, artErr = p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/artists/%s?countryCode=%s&include=profileArt", url.PathEscape(id), url.QueryEscape(cc)), nil, false, &artDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/artists/%s/relationships/tracks?countryCode=%s&collapseBy=FINGERPRINT&include=tracks,tracks.artists,tracks.albums", url.PathEscape(id), url.QueryEscape(cc)), nil, false, &tracksDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/artists/%s/relationships/albums?countryCode=%s&include=albums,albums.artists,albums.coverArt", url.PathEscape(id), url.QueryEscape(cc)), nil, false, &albumsDoc)
	}()
	wg.Wait()
	if artErr != nil {
		return nil, artErr
	}

	st := newOAStore(&artDoc, &tracksDoc, &albumsDoc)
	var trIDs, albIDs []string
	for _, ref := range tracksDoc.refs() {
		if ref.Type == "tracks" && ref.ID != "" {
			trIDs = append(trIDs, ref.ID)
			if len(trIDs) >= 20 {
				break
			}
		}
	}
	for _, ref := range albumsDoc.refs() {
		if ref.Type == "albums" && ref.ID != "" {
			albIDs = append(albIDs, ref.ID)
			if len(albIDs) >= 20 {
				break
			}
		}
	}
	p.oaHydrateRefs(ctx, st, cc, trIDs, albIDs, []string{id}, nil)

	outTracks := make([]*pluginv1.MusicTrack, 0, len(trIDs))
	for _, tid := range trIDs {
		if tr := st.trackToProto(tid, nil); tr != nil {
			outTracks = append(outTracks, tr)
		}
	}
	outAlbums := make([]*pluginv1.MusicAlbumRef, 0, len(albIDs))
	for _, aid := range albIDs {
		if a := st.albumToProto(aid); a != nil {
			outAlbums = append(outAlbums, a)
		}
	}
	return pluginv1.GetMusicArtistResponse_builder{
		Artist: st.artistToProto(id),
		Tracks: outTracks,
		Albums: outAlbums,
	}.Build(), nil
}

func (p *plugin) oaGetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	id := strings.TrimSpace(req.GetPlaylistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "playlist_id is required")
	}
	_, cred, _, err := p.oaResolveToken(ctx, false)
	if err != nil {
		return nil, err
	}
	cc := p.oaCountry(cred)
	var (
		wg       sync.WaitGroup
		plDoc    oaDoc
		itemsDoc oaDoc
		plErr    error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, plErr = p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/playlists/%s?countryCode=%s&include=coverArt,owners", url.PathEscape(id), url.QueryEscape(cc)), nil, false, &plDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/playlists/%s/relationships/items?countryCode=%s&include=items,items.artists,items.albums", url.PathEscape(id), url.QueryEscape(cc)), nil, false, &itemsDoc)
	}()
	wg.Wait()
	if plErr != nil {
		return nil, plErr
	}

	st := newOAStore(&plDoc, &itemsDoc)
	var trIDs []string
	for _, ref := range itemsDoc.refs() {
		if ref.Type == "tracks" && ref.ID != "" {
			trIDs = append(trIDs, ref.ID)
		}
	}
	p.oaHydrateRefs(ctx, st, cc, trIDs, nil, nil, []string{id})

	outTracks := make([]*pluginv1.MusicTrack, 0, len(trIDs))
	for _, tid := range trIDs {
		if tr := st.trackToProto(tid, nil); tr != nil {
			outTracks = append(outTracks, tr)
		}
	}
	return pluginv1.GetMusicPlaylistResponse_builder{
		Playlist: st.playlistToProto(id, cred.UserID),
		Tracks:   outTracks,
	}.Build(), nil
}

func (p *plugin) oaGetMusicUserLibrary(ctx context.Context) (*pluginv1.GetMusicUserLibraryResponse, error) {
	_, cred, isUser, err := p.oaResolveToken(ctx, true)
	if err != nil || !isUser {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
	}
	cc := p.oaCountry(cred)
	var (
		wg       sync.WaitGroup
		trDoc    oaDoc
		albDoc   oaDoc
		plColDoc oaDoc
		myPlDoc  oaDoc
	)
	wg.Add(4)
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, "/userCollectionTracks/me/relationships/items?sort=-addedAt&include=items,items.artists,items.albums", nil, true, &trDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, "/userCollectionAlbums/me/relationships/items?sort=-addedAt&include=items,items.artists,items.coverArt", nil, true, &albDoc)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.oaDo(ctx, http.MethodGet, "/userCollectionPlaylists/me/relationships/items?collectionView=FLAT&sort=-addedAt&include=items,items.coverArt,items.owners", nil, true, &plColDoc)
	}()
	go func() {
		defer wg.Done()
		if cred.UserID != "" {
			_, _ = p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/playlists?filter[owners.id]=%s&countryCode=%s&sort=-createdAt&include=coverArt", url.QueryEscape(cred.UserID), url.QueryEscape(cc)), nil, true, &myPlDoc)
		}
	}()
	wg.Wait()

	st := newOAStore(&trDoc, &albDoc, &plColDoc, &myPlDoc)
	var trIDs, albIDs, myPlIDs, savedPlIDs []string
	myPlSet := map[string]bool{}
	for _, ref := range trDoc.refs() {
		if ref.Type == "tracks" && ref.ID != "" {
			trIDs = append(trIDs, ref.ID)
		}
	}
	for _, ref := range albDoc.refs() {
		if ref.Type == "albums" && ref.ID != "" {
			albIDs = append(albIDs, ref.ID)
		}
	}
	for _, pl := range myPlDoc.list() {
		if pl.ID != "" && !myPlSet[pl.ID] {
			myPlSet[pl.ID] = true
			myPlIDs = append(myPlIDs, pl.ID)
		}
	}
	for _, ref := range plColDoc.refs() {
		if ref.Type == "playlists" && ref.ID != "" && !myPlSet[ref.ID] {
			savedPlIDs = append(savedPlIDs, ref.ID)
		}
	}

	allPlIDs := append(append([]string(nil), myPlIDs...), savedPlIDs...)
	p.oaHydrateRefs(ctx, st, cc, trIDs, albIDs, nil, allPlIDs)

	liked := make([]*pluginv1.MusicTrack, 0, len(trIDs))
	for _, id := range trIDs {
		if tr := st.trackToProto(id, nil); tr != nil {
			tr.SetLiked(true)
			liked = append(liked, tr)
		}
	}
	savedAlbums := make([]*pluginv1.MusicAlbumRef, 0, len(albIDs))
	for _, id := range albIDs {
		if a := st.albumToProto(id); a != nil {
			a.SetSaved(true)
			savedAlbums = append(savedAlbums, a)
		}
	}
	mine := make([]*pluginv1.MusicPlaylistRef, 0, len(myPlIDs))
	for _, id := range myPlIDs {
		if pl := st.playlistToProto(id, cred.UserID); pl != nil {
			pl.SetMine(true)
			mine = append(mine, pl)
		}
	}
	saved := make([]*pluginv1.MusicPlaylistRef, 0, len(savedPlIDs))
	for _, id := range savedPlIDs {
		if pl := st.playlistToProto(id, cred.UserID); pl != nil {
			if pl.GetMine() {
				mine = append(mine, pl)
			} else {
				pl.SetSaved(true)
				saved = append(saved, pl)
			}
		}
	}
	return pluginv1.GetMusicUserLibraryResponse_builder{
		SignedIn:       proto.Bool(true),
		LikedTracks:    liked,
		SavedAlbums:    savedAlbums,
		MyPlaylists:    mine,
		SavedPlaylists: saved,
	}.Build(), nil
}

func (p *plugin) oaGetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	_, cred, isUser, err := p.oaResolveToken(ctx, false)
	if err != nil {
		return nil, err
	}
	cc := p.oaCountry(cred)
	sid := strings.TrimSpace(req.GetStationId())
	var radioPlID string
	var doc oaDoc
	switch {
	case strings.HasPrefix(sid, "track:"):
		tid := strings.TrimPrefix(sid, "track:")
		if _, err := p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/tracks/%s/relationships/radio?countryCode=%s", url.PathEscape(tid), url.QueryEscape(cc)), nil, false, &doc); err != nil {
			return nil, err
		}
		for _, ref := range doc.refs() {
			if ref.Type == "playlists" && ref.ID != "" {
				radioPlID = ref.ID
				break
			}
		}
	case strings.HasPrefix(sid, "artist:"):
		aid := strings.TrimPrefix(sid, "artist:")
		if _, err := p.oaDo(ctx, http.MethodGet, fmt.Sprintf("/artists/%s/relationships/radio?countryCode=%s", url.PathEscape(aid), url.QueryEscape(cc)), nil, false, &doc); err != nil {
			return nil, err
		}
		for _, ref := range doc.refs() {
			if ref.Type == "playlists" && ref.ID != "" {
				radioPlID = ref.ID
				break
			}
		}
	default:
		if !isUser {
			return nil, connect.NewError(connect.CodeUnauthenticated, "TIDAL account is not linked")
		}
		if _, err := p.oaDo(ctx, http.MethodGet, "/userDailyMixes/me", nil, true, &doc); err != nil {
			return nil, err
		}
		if res, ok := doc.single(); ok {
			for _, ref := range res.Relationships["items"].refs() {
				if ref.Type == "playlists" && ref.ID != "" {
					radioPlID = ref.ID
					break
				}
			}
		}
	}
	if radioPlID == "" {
		return nil, connect.NewError(connect.CodeNotFound, "no TIDAL radio playlist found")
	}
	plResp, err := p.oaGetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{
		PlaylistId: proto.String(radioPlID),
	}.Build())
	if err != nil {
		return nil, err
	}
	name := "TIDAL Radio"
	if plResp.GetPlaylist().GetName() != "" {
		name = plResp.GetPlaylist().GetName()
	}
	return pluginv1.GetMusicStationTracksResponse_builder{
		Station: pluginv1.MusicStationRef_builder{
			Id:       proto.String(sid),
			Name:     proto.String(name),
			ImageUrl: proto.String(plResp.GetPlaylist().GetImageUrl()),
		}.Build(),
		Tracks: plResp.GetTracks(),
	}.Build(), nil
}

func (p *plugin) oaSetMusicFavorite(ctx context.Context, req *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	id := strings.TrimSpace(req.GetId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "id is required")
	}
	var path, resType string
	switch strings.ToLower(strings.TrimSpace(req.GetKind())) {
	case "track":
		path, resType = "/userCollectionTracks/me/relationships/items", "tracks"
	case "album":
		path, resType = "/userCollectionAlbums/me/relationships/items", "albums"
	case "artist":
		path, resType = "/userCollectionArtists/me/relationships/items", "artists"
	case "playlist":
		path, resType = "/userCollectionPlaylists/me/relationships/items", "playlists"
	default:
		return nil, connect.Errorf(connect.CodeUnimplemented, "unsupported favorite kind %q", req.GetKind())
	}
	method := http.MethodDelete
	if req.GetFavorite() {
		method = http.MethodPost
	}
	body := map[string]any{
		"data": []map[string]string{
			{"id": id, "type": resType},
		},
	}
	if _, err := p.oaDo(ctx, method, path, body, true, nil); err != nil {
		return nil, err
	}
	// Invalidate liked-track cache on track favorite mutations.
	if resType == "tracks" {
		if cred, ok := p.resolvedCred(ctx); ok {
			p.cacheMu.Lock()
			delete(p.likedCache, cred.UserID)
			p.cacheMu.Unlock()
		}
	}
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(req.GetFavorite())}.Build(), nil
}

func (p *plugin) oaCheckMusicLiked(ctx context.Context, req *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	if len(req.GetTrackIds()) == 0 {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	_, cred, isUser, err := p.oaResolveToken(ctx, true)
	if err != nil || !isUser {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	p.cacheMu.Lock()
	cached, hit := p.likedCache[cred.UserID]
	p.cacheMu.Unlock()

	favSet := cached.ids
	if !hit || time.Since(cached.at) >= tidalLikedCacheTTL {
		favSet = map[string]bool{}
		nextPath := "/userCollectionTracks/me/relationships/items?sort=-addedAt"
		for page := 0; page < 5 && nextPath != ""; page++ {
			var doc oaDoc
			if _, err := p.oaDo(ctx, http.MethodGet, nextPath, nil, true, &doc); err != nil {
				break
			}
			for _, ref := range doc.refs() {
				if ref.ID != "" {
					favSet[ref.ID] = true
				}
			}
			if doc.Links.Next == "" {
				break
			}
			nextPath = doc.Links.Next
		}
		p.cacheMu.Lock()
		p.likedCache[cred.UserID] = cachedLikedSet{ids: favSet, at: time.Now()}
		p.cacheMu.Unlock()
	}
	liked := make(map[string]bool, len(req.GetTrackIds()))
	for _, id := range req.GetTrackIds() {
		if favSet[id] {
			liked[id] = true
		}
	}
	return pluginv1.CheckMusicLikedResponse_builder{Liked: liked}.Build(), nil
}

func (p *plugin) oaManageMusicPlaylist(ctx context.Context, req *pluginv1.ManageMusicPlaylistRequest) (*pluginv1.ManageMusicPlaylistResponse, error) {
	action := strings.ToLower(strings.TrimSpace(req.GetAction()))
	plID := strings.TrimSpace(req.GetPlaylistId())
	switch action {
	case "create":
		name := strings.TrimSpace(req.GetName())
		if name == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist name")
		}
		body := map[string]any{
			"data": map[string]any{
				"type": "playlists",
				"attributes": map[string]any{
					"name":       name,
					"accessType": "UNLISTED",
				},
			},
		}
		var doc oaDoc
		if _, err := p.oaDo(ctx, http.MethodPost, "/playlists", body, true, &doc); err != nil {
			return nil, err
		}
		st := newOAStore(&doc)
		if res, ok := doc.single(); ok {
			pl := st.playlistToProto(res.ID, "")
			if pl != nil {
				pl.SetMine(true)
			}
			return pluginv1.ManageMusicPlaylistResponse_builder{Playlist: pl}.Build(), nil
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	case "rename":
		name := strings.TrimSpace(req.GetName())
		if plID == "" || name == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or name")
		}
		body := map[string]any{
			"data": map[string]any{
				"id":   plID,
				"type": "playlists",
				"attributes": map[string]any{
					"name": name,
				},
			},
		}
		if _, err := p.oaDo(ctx, http.MethodPatch, "/playlists/"+url.PathEscape(plID), body, true, nil); err != nil {
			return nil, err
		}
		return pluginv1.ManageMusicPlaylistResponse_builder{
			Playlist: pluginv1.MusicPlaylistRef_builder{
				Id:   proto.String(plID),
				Name: proto.String(name),
				Mine: proto.Bool(true),
			}.Build(),
		}.Build(), nil

	case "delete":
		if plID == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
		}
		if _, err := p.oaDo(ctx, http.MethodDelete, "/playlists/"+url.PathEscape(plID), nil, true, nil); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	case "add_tracks":
		if plID == "" || len(req.GetTrackIds()) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or track_ids")
		}
		items := make([]map[string]string, 0, len(req.GetTrackIds()))
		for _, id := range req.GetTrackIds() {
			if strings.TrimSpace(id) != "" {
				items = append(items, map[string]string{"id": strings.TrimSpace(id), "type": "tracks"})
			}
		}
		body := map[string]any{"data": items}
		if _, err := p.oaDo(ctx, http.MethodPost, "/playlists/"+url.PathEscape(plID)+"/relationships/items", body, true, nil); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	case "remove_tracks":
		if plID == "" || len(req.GetTrackIds()) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or track_ids")
		}
		want := make(map[string]bool, len(req.GetTrackIds()))
		for _, id := range req.GetTrackIds() {
			want[strings.TrimSpace(id)] = true
		}
		// TIDAL OpenAPI v2 requires each playlist item's meta.itemId to remove it.
		var delItems []map[string]any
		nextPath := "/playlists/" + url.PathEscape(plID) + "/relationships/items"
		for page := 0; page < 5 && nextPath != "" && len(delItems) < len(want); page++ {
			var itemsDoc oaDoc
			if _, err := p.oaDo(ctx, http.MethodGet, nextPath, nil, true, &itemsDoc); err != nil {
				return nil, err
			}
			for _, ref := range itemsDoc.refs() {
				if !want[ref.ID] {
					continue
				}
				var meta struct {
					ItemID string `json:"itemId"`
				}
				_ = json.Unmarshal(ref.Meta, &meta)
				if meta.ItemID == "" {
					continue
				}
				delItems = append(delItems, map[string]any{
					"id":   ref.ID,
					"type": ref.Type,
					"meta": map[string]string{"itemId": meta.ItemID},
				})
			}
			nextPath = itemsDoc.Links.Next
		}
		if len(delItems) == 0 {
			return &pluginv1.ManageMusicPlaylistResponse{}, nil
		}
		body := map[string]any{"data": delItems}
		if _, err := p.oaDo(ctx, http.MethodDelete, "/playlists/"+url.PathEscape(plID)+"/relationships/items", body, true, nil); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported playlist action %q", req.GetAction())
	}
}

func (p *plugin) oaGetMusicStream(ctx context.Context, req *pluginv1.GetMusicStreamRequest, cred tidalCredential) (*pluginv1.GetMusicStreamResponse, error) {
	// Standard self-serve developer.tidal.com apps do not grant full unencrypted
	// FLAC streams. Only attempt /trackManifests/{id} when the user explicitly
	// authorized the "playback" scope, and strictly reject PREVIEW or DRM manifests
	// so Mavio seamlessly falls back to cross-source playback.
	hasPlaybackScope := false
	for _, sc := range strings.Fields(cred.Scope) {
		if sc == "playback" {
			hasPlaybackScope = true
			break
		}
	}
	if !hasPlaybackScope {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "TIDAL OpenAPI v2 catalog mode does not provide direct audio streams")
	}
	id := strings.TrimSpace(req.GetTrackId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "track_id is required")
	}
	var doc oaDoc
	path := fmt.Sprintf("/trackManifests/%s?adaptive=false&formats=FLAC&formats=AACLC&manifestType=HLS&uriScheme=HTTPS&usage=PLAYBACK", url.PathEscape(id))
	if _, err := p.oaDo(ctx, http.MethodGet, path, nil, true, &doc); err != nil {
		return nil, connect.Errorf(connect.CodeNotFound, "no playable TIDAL OpenAPI stream: %v", err).WithCause(err)
	}
	res, ok := doc.single()
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, "empty TIDAL trackManifest")
	}
	var attr struct {
		TrackPresentation string          `json:"trackPresentation"`
		Formats           []string        `json:"formats"`
		URI               string          `json:"uri"`
		DRMData           json.RawMessage `json:"drmData"`
	}
	if err := json.Unmarshal(res.Attributes, &attr); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, "invalid TIDAL trackManifest")
	}
	if !strings.EqualFold(attr.TrackPresentation, "FULL") || strings.TrimSpace(attr.URI) == "" {
		return nil, connect.NewError(connect.CodeNotFound, "TIDAL OpenAPI returned preview-only manifest")
	}
	if drm := bytes.TrimSpace(attr.DRMData); len(drm) > 0 && string(drm) != "null" && string(drm) != "{}" {
		return nil, connect.NewError(connect.CodeNotFound, "TIDAL OpenAPI stream is DRM-protected")
	}
	if !strings.HasPrefix(attr.URI, "http://") && !strings.HasPrefix(attr.URI, "https://") {
		return nil, connect.NewError(connect.CodeNotFound, "TIDAL OpenAPI manifest URI is not direct HTTP")
	}
	lowerURI := strings.ToLower(attr.URI)
	if strings.Contains(lowerURI, ".m3u8") || strings.Contains(lowerURI, ".mpd") {
		return nil, connect.NewError(connect.CodeNotFound, "TIDAL OpenAPI returned segmented manifest; falling back to cross-source playback")
	}
	qual, fmtName, bitrate := "high", "m4a", int32(320)
	for _, f := range attr.Formats {
		switch strings.ToUpper(f) {
		case "FLAC_HIRES":
			qual, fmtName, bitrate = "hires", "flac", 2304
		case "FLAC":
			if qual != "hires" {
				qual, fmtName, bitrate = "lossless", "flac", 1411
			}
		}
	}
	return pluginv1.GetMusicStreamResponse_builder{
		Url:         proto.String(attr.URI),
		Format:      proto.String(fmtName),
		Quality:     proto.String(qual),
		BitrateKbps: proto.Int32(bitrate),
		SourceName:  proto.String("TIDAL"),
	}.Build(), nil
}
