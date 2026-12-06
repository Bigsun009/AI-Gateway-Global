package devkit

import (
	"aigateway/internal/durable"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

type Feed struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	URL      string `json:"url"`
}

var researchFeeds = []Feed{
	{"infoq", "en", "https://feed.infoq.com/"},
	{"go", "en", "https://go.dev/blog/feed.atom"},
	{"rust", "en", "https://blog.rust-lang.org/feed.xml"},
	{"habr", "ru", "https://habr.com/ru/rss/hubs/go/articles/?fl=ru"},
	{"heise", "de", "https://www.heise.de/developer/rss/news-atom.xml"},
}

type Publication struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Date  string `json:"date,omitempty"`
}
type FeedResult struct {
	Feed         Feed          `json:"feed"`
	State        string        `json:"state"`
	Updated      time.Time     `json:"updated"`
	Publications []Publication `json:"publications"`
}
type ResearchDB struct {
	Schema      int          `json:"schema"`
	LastAttempt time.Time    `json:"last_attempt"`
	Feeds       []FeedResult `json:"feeds"`
}
type ResearchReport struct {
	Enabled     bool         `json:"enabled"`
	LastAttempt time.Time    `json:"last_attempt"`
	Feeds       []FeedStatus `json:"feeds"`
	Policy      string       `json:"policy"`
}
type FeedStatus struct {
	ID       string    `json:"id"`
	Language string    `json:"language"`
	State    string    `json:"state"`
	Updated  time.Time `json:"updated"`
	Count    int       `json:"count"`
}

const researchLimit = 2 << 20
const refreshInterval = 24 * time.Hour

func ResearchEnabled(root string) (bool, error) {
	b, e := readState(root, "Research.enabled", 16)
	if os.IsNotExist(e) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	switch string(b) {
	case "on\n":
		return true, nil
	case "off\n":
		return false, nil
	}
	return false, fmt.Errorf("invalid research setting")
}
func SetResearch(root string, on bool) error {
	v := "off\n"
	if on {
		v = "on\n"
	}
	return writeState(root, "Research.enabled", []byte(v))
}
func ReadResearch(root string) (ResearchDB, error) {
	d := ResearchDB{Schema: 1, Feeds: []FeedResult{}}
	b, e := readState(root, "Research.json", researchLimit)
	if os.IsNotExist(e) {
		return d, nil
	}
	if e != nil {
		return d, e
	}
	if e = decodeStrict(b, &d); e != nil {
		return d, e
	}
	if d.Schema != 1 || len(d.Feeds) > len(researchFeeds) {
		return d, fmt.Errorf("invalid research snapshot")
	}
	seen := map[string]bool{}
	for _, f := range d.Feeds {
		known := false
		for _, a := range researchFeeds {
			if a == f.Feed {
				known = true
			}
		}
		if !known || seen[f.Feed.ID] || len(f.Publications) > 64 || (f.State != "ok" && f.State != "failed") {
			return d, fmt.Errorf("invalid research feed")
		}
		seen[f.Feed.ID] = true
		for _, p := range f.Publications {
			if !safeText(p.Title, 512) || !httpsURL(p.URL) || len(p.Date) > 128 {
				return d, fmt.Errorf("invalid publication")
			}
		}
	}
	return d, nil
}
func ResearchStatus(root string) (ResearchReport, error) {
	r := ResearchReport{Policy: "Untrusted publication metadata only; never promoted to recommendations automatically.", Feeds: []FeedStatus{}}
	on, e := ResearchEnabled(root)
	if e != nil {
		return r, e
	}
	r.Enabled = on
	d, e := ReadResearch(root)
	if e != nil {
		return r, e
	}
	r.LastAttempt = d.LastAttempt
	for _, f := range researchFeeds {
		s := FeedStatus{ID: f.ID, Language: f.Language, State: "not_fetched"}
		for _, p := range d.Feeds {
			if p.Feed == f {
				s.State = p.State
				s.Updated = p.Updated
				s.Count = len(p.Publications)
			}
		}
		r.Feeds = append(r.Feeds, s)
	}
	return r, nil
}

type feedItem struct {
	Title string `xml:"title"`
	Links []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
		Text string `xml:",chardata"`
	} `xml:"link"`
	PubDate   string `xml:"pubDate"`
	Published string `xml:"published"`
	Updated   string `xml:"updated"`
}

func parseFeed(b []byte) ([]Publication, error) {
	var d struct {
		XMLName xml.Name
		Channel struct {
			Items []feedItem `xml:"item"`
		} `xml:"channel"`
		Entries []feedItem `xml:"entry"`
	}
	if len(b) > 1<<20 {
		return nil, fmt.Errorf("feed too large")
	}
	if e := xml.Unmarshal(b, &d); e != nil {
		return nil, e
	}
	if d.XMLName.Local != "rss" && d.XMLName.Local != "feed" {
		return nil, fmt.Errorf("unsupported feed")
	}
	items := d.Channel.Items
	if d.XMLName.Local == "feed" {
		items = d.Entries
	}
	out := []Publication{}
	seen := map[string]bool{}
	for _, i := range items {
		title := strings.Join(strings.Fields(i.Title), " ")
		if !safeText(title, 512) {
			continue
		}
		link := ""
		for _, l := range i.Links {
			if l.Rel != "" && l.Rel != "alternate" {
				continue
			}
			link = l.Href
			if link == "" {
				link = strings.TrimSpace(l.Text)
			}
			if httpsURL(link) {
				break
			}
			link = ""
		}
		if link == "" || seen[link] {
			continue
		}
		date := i.PubDate
		if date == "" {
			date = i.Published
		}
		if date == "" {
			date = i.Updated
		}
		date = strings.TrimSpace(date)
		if !safeText(date, 128) {
			date = ""
		}
		out = append(out, Publication{title, link, date})
		seen[link] = true
		if len(out) == 64 {
			break
		}
	}
	return out, nil
}
func publicIP(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !a.IsLoopback() && !a.IsLinkLocalUnicast() && !netip.MustParsePrefix("100.64.0.0/10").Contains(a)
}
func researchClient() *http.Client {
	t := &http.Transport{DisableKeepAlives: true, DisableCompression: true, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			h, p, e := net.SplitHostPort(addr)
			if e != nil {
				return nil, e
			}
			if p != "443" {
				return nil, fmt.Errorf("HTTPS only")
			}
			ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", h)
			if e != nil {
				return nil, e
			}
			d := net.Dialer{Timeout: 4 * time.Second}
			for _, ip := range ips {
				if publicIP(ip) {
					c, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), p))
					if e == nil {
						return c, nil
					}
				}
			}
			return nil, fmt.Errorf("no reachable public endpoint")
		}}
	return &http.Client{Transport: t, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func fetchFeed(ctx context.Context, c *http.Client, f Feed) ([]Publication, error) {
	u, e := url.Parse(f.URL)
	if e != nil || u.Scheme != "https" || u.User != nil {
		return nil, fmt.Errorf("invalid feed")
	}
	q, e := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if e != nil {
		return nil, e
	}
	q.Header.Set("User-Agent", "AI-DevKit/Research")
	q.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml")
	r, e := c.Do(q)
	if e != nil {
		return nil, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("feed HTTP %d", r.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if e != nil {
		return nil, e
	}
	return parseFeed(b)
}

// The OS releases lock ownership after an unclean exit.
// Metadata snapshots stay bounded and old successful content survives failure.
func refreshResearch(ctx context.Context, root string, c *http.Client, force bool) error {
	lock, e := statePath(root, "Research.lock")
	if e != nil {
		return e
	}
	// Do not remove the lock file: another process could already hold it.
	// The OS releases ownership on process exit, including a crash.
	if e = regular(lock); e != nil && !os.IsNotExist(e) {
		return fmt.Errorf("research lock is not a regular file (legacy directory: stop all DevKit instances and inspect it): %w", e)
	}
	f, e := os.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return e
	}
	current, e := os.Lstat(lock)
	if e != nil || !current.Mode().IsRegular() || !os.SameFile(st, current) || st.Size() != 0 {
		return fmt.Errorf("invalid research lock file")
	}
	if e = durable.LockExclusive(f); e != nil {
		return fmt.Errorf("research already owned: %w", e)
	}
	d, e := ReadResearch(root)
	if e != nil {
		return e
	}
	now := time.Now().UTC()
	if !force && !d.LastAttempt.IsZero() && now.Sub(d.LastAttempt) < refreshInterval {
		return nil
	}
	save := func() error {
		b, e := json.Marshal(d)
		if e != nil {
			return e
		}
		if len(b) > researchLimit {
			return fmt.Errorf("research snapshot too large")
		}
		return writeState(root, "Research.json", b)
	}
	d.LastAttempt = now
	if e = save(); e != nil {
		return e
	}
	failed := 0
	for _, f := range researchFeeds {
		if e = ctx.Err(); e != nil {
			return e
		}
		if !force {
			on, err := ResearchEnabled(root)
			if err != nil {
				return err
			}
			if !on {
				return nil
			}
		}
		idx := -1
		for i, r := range d.Feeds {
			if r.Feed == f {
				idx = i
			}
		}
		if idx < 0 {
			d.Feeds = append(d.Feeds, FeedResult{Feed: f, State: "failed", Publications: []Publication{}})
			idx = len(d.Feeds) - 1
		}
		p, err := fetchFeed(ctx, c, f)
		if err != nil || len(p) == 0 {
			d.Feeds[idx].State = "failed"
			failed++
		} else {
			d.Feeds[idx].State = "ok"
			d.Feeds[idx].Updated = time.Now().UTC()
			d.Feeds[idx].Publications = p
		}
		if e = save(); e != nil {
			return e
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d feed(s) unavailable; retained previous metadata", failed)
	}
	return nil
}
func RefreshResearch(ctx context.Context, root string) error {
	c := researchClient()
	defer c.CloseIdleConnections()
	return refreshResearch(ctx, root, c, true)
}
func startResearch(root string) func() {
	on, e := ResearchEnabled(root)
	if e != nil {
		fmt.Fprintln(os.Stderr, "Research:", e)
	}
	if !on || e != nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		c := researchClient()
		defer c.CloseIdleConnections()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				on, e := ResearchEnabled(root)
				if e != nil || !on {
					return
				}
				if e = refreshResearch(ctx, root, c, false); e != nil && ctx.Err() == nil {
					fmt.Fprintln(os.Stderr, "Research:", e)
				}
				timer.Reset(refreshInterval)
			}
		}
	}()
	return func() { cancel(); <-done }
}
