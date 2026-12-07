package amule

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/mavioai/mavio/plugins/download-clients/internal/client"
)

// settings are the settings of aMule.
type settings struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Password string `json:"password"`
	// UseSSL is set by containers, as for clients over HTTP; aMule's
	// External Connections take none.
	UseSSL bool `json:"use_ssl"`
	// Search lets aMule's searches be an indexer.
	Search bool `json:"search"`
	// SearchNetwork is what aMule searches: "auto", "global" (the eD2k
	// servers), "local" (its eD2k server) or "kad".
	SearchNetwork string `json:"search_network"`
	// SearchSeconds is how long a search collects results.
	SearchSeconds int `json:"search_seconds"`
}

// The search networks.
const (
	networkAuto   = "auto"
	networkGlobal = "global"
	networkLocal  = "local"
	networkKad    = "kad"
)

// The search types of tagSearchType.
var searchTypes = map[string]uint64{networkLocal: 0, networkGlobal: 1, networkKad: 2}

func (s *settings) validate() error {
	switch {
	case strings.TrimSpace(s.Host) == "":
		return errors.New("host: must not be empty")
	case s.Port < 1 || s.Port > 65535:
		return errors.New("port: must be between 1 and 65535")
	case s.Password == "":
		return errors.New("password: must not be empty, as aMule refuses connections without one")
	case s.SearchSeconds < 5 || s.SearchSeconds > 300:
		return errors.New("search seconds: must be between 5 and 300")
	}
	if _, ok := searchTypes[s.SearchNetwork]; !ok && s.SearchNetwork != networkAuto {
		return fmt.Errorf("search network: unknown %q", s.SearchNetwork)
	}
	return nil
}

// Definitions returns the definition of aMule.
func Definitions() []client.Definition {
	return []client.Definition{{
		ID: "amule", Name: "aMule", Protocol: client.Ed2k,
		Description: "aMule, an eD2k and Kad client, over its External Connections; its searches are an indexer too",
		Fields: []client.Field{
			{Name: "host", Label: "Host", Type: client.FieldText, Default: "localhost"},
			{Name: "port", Label: "Port", Type: client.FieldNumber, Default: 4712, HelpText: "aMule's External Connections port"},
			{Name: "password", Label: "Password", Type: client.FieldText, Secret: true, HelpText: "aMule's External Connections password"},
			{Name: "search", Label: "Search", Type: client.FieldCheckbox, Default: true, HelpText: "Search the eD2k network and Kad through aMule, as an indexer"},
			{Name: "search_network", Label: "Search network", Type: client.FieldSelect, Default: networkAuto, Advanced: true, Options: []client.Option{
				{Value: networkAuto, Label: "The eD2k servers when connected to one, else Kad"},
				{Value: networkGlobal, Label: "The eD2k servers"},
				{Value: networkLocal, Label: "The eD2k server connected to"},
				{Value: networkKad, Label: "Kad"},
			}},
			{Name: "search_seconds", Label: "Search time", Type: client.FieldNumber, Default: 30, Advanced: true, HelpText: "Seconds a search collects results"},
		},
		New: func(raw []byte, env client.Env) (client.Client, error) {
			s := settings{Host: "localhost", Port: 4712, Search: true, SearchNetwork: networkAuto, SearchSeconds: 30}
			if err := client.Decode(raw, &s); err != nil {
				return nil, err
			}
			if err := s.validate(); err != nil {
				return nil, err
			}
			var d net.Dialer
			return &aMule{settings: s, env: env, dial: d.DialContext}, nil
		},
	}}
}

// aMule is aMule over its External Connections.
type aMule struct {
	settings settings
	env      client.Env
	dial     func(ctx context.Context, network, addr string) (net.Conn, error)

	// searching serializes searches: aMule keeps the results of one.
	searching sync.Mutex
}

// connect signs in to aMule.
func (a *aMule) connect(ctx context.Context) (*conn, error) {
	addr := net.JoinHostPort(a.settings.Host, strconv.Itoa(a.settings.Port))
	nc, err := a.dial(ctx, "tcp", addr)
	if err != nil {
		return nil, &client.UnavailableError{Err: err}
	}
	c := newConn(nc)
	if err := c.login(ctx, a.settings.Password); err != nil {
		_ = c.Close()
		if errors.Is(err, errAuth) {
			return nil, &client.AuthError{Err: err}
		}
		return nil, &client.UnavailableError{Err: err}
	}
	return c, nil
}

// request sends one request on a connection of its own.
func (a *aMule) request(ctx context.Context, p packet) (packet, error) {
	c, err := a.connect(ctx)
	if err != nil {
		return packet{}, err
	}
	defer c.Close()
	resp, err := c.do(ctx, p)
	if err != nil {
		return packet{}, &client.UnavailableError{Err: err}
	}
	return resp, nil
}

// Host implements client.Client.
func (a *aMule) Host() string { return a.settings.Host }

// Add implements client.Client: aMule takes the release's ed2k link.
func (a *aMule) Add(ctx context.Context, rel *client.Release) (string, error) {
	link, ok := ParseLink(rel.Ed2kURL)
	if !ok {
		return "", client.Rejected("aMule takes only eD2k file links")
	}
	if slices.ContainsFunc(rel.BlocklistedHashes, func(h string) bool { return strings.EqualFold(h, link.Hash) }) {
		return "", client.ErrReleaseBlocked
	}
	resp, err := a.request(ctx, packet{op: opAddLink, tags: []tag{stringTag(tagString, rel.Ed2kURL)}})
	if err != nil {
		return "", err
	}
	switch resp.op {
	case opNoop:
	case opFailed:
		if !a.has(ctx, link.Hash) {
			return "", client.Rejected("aMule refused the link: %s", resp.message())
		}
		// The file was added before.
	default:
		return "", fmt.Errorf("unexpected answer %#x to adding a link", resp.op)
	}
	return link.Hash, nil
}

// has reports whether aMule downloads or shares a file.
func (a *aMule) has(ctx context.Context, hash string) bool {
	items, err := a.Items(ctx, client.Options{})
	return err == nil && slices.ContainsFunc(items, func(it client.Item) bool { return it.ID == hash })
}

// The status of part files.
const (
	psReady        = 0
	psEmpty        = 1
	psError        = 4
	psInsufficient = 5
	psPaused       = 7
	psComplete     = 9
)

// Items implements client.Client: the files aMule downloads, and those it
// shares, which completed downloads become.
func (a *aMule) Items(ctx context.Context, opts client.Options) ([]client.Item, error) {
	c, err := a.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	queue, err := c.do(ctx, packet{op: opGetDloadQueue})
	if err != nil {
		return nil, &client.UnavailableError{Err: err}
	}
	shared, err := c.do(ctx, packet{op: opGetSharedFiles})
	if err != nil {
		return nil, &client.UnavailableError{Err: err}
	}
	if queue.op != opDloadQueue || shared.op != opSharedFiles {
		return nil, fmt.Errorf("unexpected answers %#x and %#x to listing files", queue.op, shared.op)
	}
	var items []client.Item
	seen := map[string]bool{}
	for _, t := range queue.tags {
		if t.name != tagPartfile {
			continue
		}
		it := partFileItem(t)
		if it.ID != "" && !seen[it.ID] {
			seen[it.ID] = true
			items = append(items, it)
		}
	}
	for _, t := range shared.tags {
		if t.name != tagKnownfile {
			continue
		}
		it := knownFileItem(t)
		if it.ID == "" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		it.CanMoveFiles, it.CanBeRemoved = opts.RemoveCompletedDownloads, opts.RemoveCompletedDownloads
		items = append(items, it)
	}
	return items, nil
}

// partFileItem returns the item of a file aMule downloads.
func partFileItem(t tag) client.Item {
	it := client.Item{Status: client.Downloading}
	v := func(name uint16) uint64 { c, _ := t.child(name); return c.uint() }
	if h, ok := t.child(tagPartfileHash); ok {
		it.ID = h.hash()
	}
	n, _ := t.child(tagPartfileName)
	it.Title = n.string()
	it.TotalSize = int64(v(tagPartfileSizeFull))
	it.RemainingSize = max(it.TotalSize-int64(v(tagPartfileSizeDone)), 0)
	if speed := int64(v(tagPartfileSpeed)); speed > 0 {
		d := time.Duration(it.RemainingSize/speed) * time.Second
		it.RemainingTime = &d
	}
	status := v(tagPartfileStatus)
	switch {
	case v(tagPartfileStopped) != 0 || status == psPaused:
		it.Status = client.Paused
	case status == psError:
		it.Status, it.Message = client.Warning, "aMule could not read or write the file"
	case status == psInsufficient:
		it.Status, it.Message = client.Warning, "Not enough disk space"
	case (status == psReady || status == psEmpty) && v(tagPartfileXfer) == 0 && it.RemainingSize == it.TotalSize:
		it.Status = client.Queued
		if v(tagPartfileSources) == 0 {
			it.Message = "No sources found yet"
		}
	}
	return it
}

// knownFileItem returns the item of a file aMule shares: a completed
// download, in its folder.
func knownFileItem(t tag) client.Item {
	it := client.Item{Status: client.Completed}
	if h, ok := t.child(tagPartfileHash); ok {
		it.ID = h.hash()
	}
	n, _ := t.child(tagPartfileName)
	it.Title = n.string()
	size, _ := t.child(tagPartfileSizeFull)
	it.TotalSize = int64(size.uint())
	dir, _ := t.child(tagKnownfileFilename)
	if d := dir.string(); d != "" && it.Title != "" {
		it.OutputPath = path.Join(d, it.Title)
	}
	return it
}

// Remove implements client.Client: a download is cancelled, which deletes
// its part file. aMule cannot delete completed files, which the server
// moves when importing; it is told to read its shared folders again.
func (a *aMule) Remove(ctx context.Context, item client.Item, deleteData bool) error {
	h, err := hashTag(tagPartfile, item.ID)
	if err != nil {
		return err
	}
	if item.Status != client.Completed {
		resp, err := a.request(ctx, packet{op: opPartfileDelete, tags: []tag{h}})
		if err != nil {
			return err
		}
		if resp.op == opFailed {
			return fmt.Errorf("aMule did not cancel %s: %s", item.Title, resp.message())
		}
		return nil
	}
	if deleteData {
		a.env.Log.InfoContext(ctx, "aMule cannot delete completed files; leaving them", "file", item.Title)
	}
	_, err = a.request(ctx, packet{op: opSharedFilesReload})
	return err
}

// Info implements client.Client.
func (a *aMule) Info(context.Context) (client.Info, error) {
	return client.Info{IsLocalhost: client.IsLocalhost(a.settings.Host)}, nil
}

// Test implements client.Client: aMule signs in, and warns when it is
// connected to neither an eD2k server nor Kad.
func (a *aMule) Test(ctx context.Context) error {
	state, err := a.connState(ctx)
	if err != nil {
		return err
	}
	if state&(connEd2k|connKad) == 0 {
		return client.Warn("aMule is connected to neither an eD2k server nor Kad yet, so it cannot download or search")
	}
	return nil
}

// connState returns aMule's connection state.
func (a *aMule) connState(ctx context.Context) (uint64, error) {
	resp, err := a.request(ctx, packet{op: opGetConnState})
	if err != nil {
		return 0, err
	}
	t, ok := resp.tag(tagConnState)
	if !ok {
		return 0, fmt.Errorf("unexpected answer %#x to the connection state", resp.op)
	}
	return t.uint(), nil
}

// Searches implements client.Searcher.
func (a *aMule) Searches() bool { return a.settings.Search }

// Search implements client.Searcher: aMule searches the network of the
// settings for files of the query, collecting results for the search
// time or until the search ends.
func (a *aMule) Search(ctx context.Context, q client.SearchQuery) ([]client.SearchResult, error) {
	if strings.TrimSpace(q.Text) == "" {
		return nil, nil
	}
	a.searching.Lock()
	defer a.searching.Unlock()
	c, err := a.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	network := a.settings.SearchNetwork
	if network == networkAuto {
		resp, err := c.do(ctx, packet{op: opGetConnState})
		if err != nil {
			return nil, &client.UnavailableError{Err: err}
		}
		state, _ := resp.tag(tagConnState)
		switch s := state.uint(); {
		case s&connEd2k != 0:
			network = networkGlobal
		case s&connKadRunning != 0:
			network = networkKad
		default:
			return nil, &client.UnavailableError{Err: errors.New("aMule is connected to neither an eD2k server nor Kad")}
		}
	}
	children := []tag{stringTag(tagSearchName, keywords(q.Text)), stringTag(tagSearchFileType, "")}
	if q.MinSize > 0 {
		children = append(children, intTag(tagSearchMinSize, uint64(q.MinSize)))
	}
	if q.MaxSize > 0 {
		children = append(children, intTag(tagSearchMaxSize, uint64(q.MaxSize)))
	}
	resp, err := c.do(ctx, packet{op: opSearchStart, tags: []tag{intTag(tagSearchType, searchTypes[network], children...)}})
	if err != nil {
		return nil, &client.UnavailableError{Err: err}
	}
	if resp.op != opStrings {
		return nil, fmt.Errorf("aMule did not search: %s", resp.message())
	}
	if err := a.waitSearch(ctx, c, network); err != nil {
		return nil, err
	}
	resp, err = c.do(ctx, packet{op: opSearchResults})
	if err != nil {
		return nil, &client.UnavailableError{Err: err}
	}
	if _, err := c.do(ctx, packet{op: opSearchStop}); err != nil {
		a.env.Log.DebugContext(ctx, "stop aMule's search", "err", err)
	}
	return searchResults(resp), nil
}

// keywords returns the words of a search's text, apart: eD2k servers
// find nothing of a word with punctuation inside, such as "ATID-555",
// which they index as "ATID" and "555".
func keywords(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }), " ")
}

// searchPoll is how often a search's progress is read.
const searchPoll = 2 * time.Second

// waitSearch waits for a search to end, or for the search time.
func (a *aMule) waitSearch(ctx context.Context, c *conn, network string) error {
	deadline := time.Now().Add(time.Duration(a.settings.SearchSeconds) * time.Second)
	for {
		wait := min(searchPoll, time.Until(deadline))
		if wait <= 0 {
			return nil
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
		resp, err := c.do(ctx, packet{op: opSearchProgress})
		if err != nil {
			return &client.UnavailableError{Err: err}
		}
		s, _ := resp.tag(tagSearchStatus)
		if searchDone(network, s.uint()) {
			return nil
		}
	}
}

// searchDone reports whether a search's status is that of its end: Kad's
// 0xFFFE, the local server's 0 after its 0xFFFF, and all eD2k servers
// asked.
func searchDone(network string, status uint64) bool {
	switch network {
	case networkKad:
		return status == 0xFFFE
	case networkLocal:
		return status == 0
	}
	return status >= 100 && status != 0xFFFF && status != 0xFFFE
}

// searchResults returns the files of search results, with their links.
func searchResults(resp packet) []client.SearchResult {
	var out []client.SearchResult
	for _, t := range resp.tags {
		if t.name != tagSearchFile {
			continue
		}
		h, ok := t.child(tagPartfileHash)
		n, _ := t.child(tagPartfileName)
		size, _ := t.child(tagPartfileSizeFull)
		if !ok || len(h.data) != 16 || n.string() == "" || size.uint() == 0 {
			continue
		}
		sources, _ := t.child(tagPartfileSources)
		complete, _ := t.child(tagPartfileXfer)
		r := client.SearchResult{
			Name: n.string(), Size: int64(size.uint()), Hash: h.hash(),
			Sources: int(sources.uint()), CompleteSources: int(complete.uint()),
		}
		r.Link = Link{Name: r.Name, Size: r.Size, Hash: r.Hash}.String()
		out = append(out, r)
	}
	return out
}

// Link is an eD2k file link, ed2k://|file|name|size|hash|/.
type Link struct {
	Name string
	Size int64
	// Hash is in upper-case hex.
	Hash string
}

// String returns the link, its name escaped as eMule escapes it.
func (l Link) String() string {
	return "ed2k://|file|" + url.PathEscape(l.Name) + "|" + strconv.FormatInt(l.Size, 10) + "|" + l.Hash + "|/"
}

// ParseLink parses an eD2k file link.
func ParseLink(s string) (Link, bool) {
	s = strings.TrimSpace(s)
	const scheme = "ed2k://"
	if len(s) < len(scheme) || !strings.EqualFold(s[:len(scheme)], scheme) {
		return Link{}, false
	}
	parts := strings.Split(s[len(scheme):], "|")
	if len(parts) < 5 || parts[0] != "" || !strings.EqualFold(parts[1], "file") || parts[2] == "" {
		return Link{}, false
	}
	size, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || size <= 0 {
		return Link{}, false
	}
	if _, err := hashTag(0, parts[4]); err != nil {
		return Link{}, false
	}
	name := parts[2]
	if n, err := url.PathUnescape(name); err == nil {
		name = n
	}
	return Link{Name: name, Size: size, Hash: strings.ToUpper(parts[4])}, true
}
