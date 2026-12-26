package dashboard

import (
	"context"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/marcomontalbano/tailserve/internal/discovery"
)

const (
	// titleTimeout bounds one title request, so a hung Service cannot stall the Dashboard.
	titleTimeout = time.Second
	// titleTTL is how long a title, or its absence, is kept before the Service is asked again.
	titleTTL = 30 * time.Second
	// titleReadLimit is how much of the page is searched for its <title>.
	titleReadLimit = 64 << 10
)

var titlePattern = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// titleKey identifies a listening process, so a port reused by another process is asked again.
type titleKey struct {
	pid  int
	port uint16
}

type cachedTitle struct {
	title     string
	fetchedAt time.Time
}

// titleCache remembers the served page title of each Service.
type titleCache struct {
	mutex   sync.Mutex
	entries map[titleKey]cachedTitle
	client  *http.Client
}

func newTitleCache() *titleCache {
	return &titleCache{
		entries: map[titleKey]cachedTitle{},
		client:  &http.Client{Timeout: titleTimeout},
	}
}

// lookup returns the page title of service, fetching it when the cache has none fresh.
// A Service that is not a web page, or has no title, gets "".
func (c *titleCache) lookup(service discovery.Service) string {
	// Fetching the Dashboard's own page from inside it would never end.
	if service.PID == os.Getpid() {
		return ""
	}
	key := titleKey{service.PID, service.Port}
	c.mutex.Lock()
	entry, found := c.entries[key]
	c.mutex.Unlock()
	if found && time.Since(entry.fetchedAt) < titleTTL {
		return entry.title
	}
	title := c.fetch(service)
	c.mutex.Lock()
	c.entries[key] = cachedTitle{title: title, fetchedAt: time.Now()}
	c.mutex.Unlock()
	return title
}

func (c *titleCache) fetch(service discovery.Service) string {
	ctx, cancel := context.WithTimeout(context.Background(), titleTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(hostOf(service), strconv.Itoa(int(service.Port)))+"/", nil)
	if err != nil {
		return ""
	}
	request.Header.Set("Accept", "text/html")
	response, err := c.client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if !strings.Contains(response.Header.Get("Content-Type"), "html") {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(response.Body, titleReadLimit))
	return titleOf(string(body))
}

// hostOf picks an address that reaches service from this machine.
func hostOf(service discovery.Service) string {
	for _, address := range service.Addresses {
		if address == "127.0.0.1" || address == "[::1]" {
			return strings.Trim(address, "[]")
		}
	}
	for _, address := range service.Addresses {
		if address != "*" {
			return strings.Trim(address, "[]")
		}
	}
	return "127.0.0.1"
}

// titleOf returns the text of the first <title> of page, with whitespace collapsed; "" when it has none.
func titleOf(page string) string {
	match := titlePattern.FindStringSubmatch(page)
	if match == nil {
		return ""
	}
	return strings.Join(strings.Fields(html.UnescapeString(match[1])), " ")
}
