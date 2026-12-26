package dashboard

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/marcomontalbano/tailserve/internal/discovery"
)

func TestTitleOf(t *testing.T) {
	for page, want := range map[string]string{
		"<html><head><TITLE>\n  Lavish   board &amp; notes </TITLE></head>": "Lavish board & notes",
		"<html><body>no title</body></html>":                                "",
		`<title lang="en">Plain</title>`:                                    "Plain",
	} {
		if got := titleOf(page); got != want {
			t.Errorf("titleOf(%q) = %q, want %q", page, got, want)
		}
	}
}

func TestLookupReadsTheServedTitleOfARunningServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<title>Tailnet panel</title>"))
	}))
	defer server.Close()
	_, portText, _ := net.SplitHostPort(server.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)

	got := newTitleCache().lookup(discovery.Service{PID: 1, Port: uint16(port), Addresses: []string{"127.0.0.1"}})

	if got != "Tailnet panel" {
		t.Errorf("lookup = %q, want %q", got, "Tailnet panel")
	}
}
