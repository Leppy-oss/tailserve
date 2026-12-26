package dashboard

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marcomontalbano/tailserve/internal/discovery"
	"github.com/marcomontalbano/tailserve/internal/status"
)

// websiteRepository has a GitHub remote and holds the folder /Users/me/marcomontalbano.github.io/packages/website.
var websiteRepository = &discovery.Repository{Root: "/Users/me/marcomontalbano.github.io", Owner: "marcomontalbano", Name: "marcomontalbano.github.io", WebURL: "https://github.com/marcomontalbano/marcomontalbano.github.io"}

// scratchRepository has no remote.
var scratchRepository = &discovery.Repository{Root: "/Users/me/scratch", Name: "scratch"}

func TestLinksAreNamedByTitleThenScriptThenRepository(t *testing.T) {
	t.Setenv("HOME", "/Users/me")
	titles := map[uint16]string{5174: "Docs preview", 9001: "Scratch board"}
	titleOf := func(service discovery.Service) string { return titles[service.Port] }
	rows := []status.Row{
		{Service: discovery.Service{Port: 9000, ProcessName: "python3", Script: "server.py", Folder: "/Users/me/scratch", Repository: scratchRepository}, State: status.Served, Detail: "https://m:9000"},
		{Service: discovery.Service{Port: 9001, ProcessName: "python3", Script: "server.py"}, State: status.Served, Detail: "https://m:9001"},
		{Service: discovery.Service{Port: 5174, ProcessName: "node", Tool: "vite", Script: "dev.mjs", Folder: "/Users/me/marcomontalbano.github.io/packages/website", Repository: websiteRepository}, State: status.Served, Detail: "https://m:5174"},
		{Service: discovery.Service{Port: 5173, ProcessName: "node", Tool: "astro dev", Folder: "/Users/me/marcomontalbano.github.io", Repository: websiteRepository}, State: status.ServedOutsideTailserve, Detail: "https://m:5173"},
		{Service: discovery.Service{Port: 3000, ProcessName: "ruby", Folder: "/Users/me/blog"}, State: status.NotAllowed},
		{Service: discovery.Service{Port: 8080, ProcessName: "bun"}, State: status.Served, Detail: "https://m:8080"},
	}

	groups := singleGroup(dashboardLinks(rows, false, false, titleOf))

	if len(groups) != 1 || groups[0].Name != "Services" {
		t.Fatalf("got groups %+v, want one group named Services", groups)
	}
	var got []string
	for _, serviceLink := range groups[0].Links {
		got = append(got, fmt.Sprintf("%d=%s", serviceLink.Port, serviceLink.Name))
	}
	want := []string{
		"5173=marcomontalbano.github.io",
		"5174=Docs preview",
		"9000=server.py",
		"8080=bun on 8080",
		"9001=Scratch board",
	}
	if !slices.Equal(got, want) {
		t.Errorf("link names = %v, want %v", got, want)
	}
}

func TestHandlerRendersLinks(t *testing.T) {
	t.Setenv("HOME", "/Users/me")
	snapshot := status.Snapshot{Hostname: "machine.tailnet.ts.net", Rows: []status.Row{
		{Service: discovery.Service{Port: 5173, PID: 4242, ProcessName: "node", Tool: "vite", Folder: "/Users/me/marcomontalbano.github.io/packages/website", Repository: websiteRepository}, State: status.Served, Detail: "https://m:5173"},
		{Service: discovery.Service{Port: 4321, PID: 4343, ProcessName: "node", Tool: "astro dev"}, State: status.ServedOutsideTailserve, Detail: "https://m:8443"},
	}}
	recorder := httptest.NewRecorder()
	Handler(func() status.Snapshot { return snapshot }, false).ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))

	body := recorder.Body.String()
	for _, expected := range []string{
		`<title>tailserve</title>`,
		`<h2 id="group-0">Services<span class="count">2</span></h2>`,
		`<a class="service" href="https://m:5173" target="_blank" rel="noopener">`,
		`<span class="visually-hidden">(opens in a new tab)</span>`,
		`<span class="name">marcomontalbano.github.io</span>`,
		`<span class="location">packages/website</span>`,
		`<button type="button" class="remove" data-pid="4242" data-port="5173"`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("the page is missing %q:\n%s", expected, body)
		}
	}
	for _, clutter := range []string{`class="port"`, `class="tool"`, "icon-button", "github.com/marcomontalbano/marcomontalbano.github.io", "served outside tailserve"} {
		if strings.Contains(body, clutter) {
			t.Errorf("the page still shows %q", clutter)
		}
	}
}

func TestHandlerRendersEmptyDashboard(t *testing.T) {
	recorder := httptest.NewRecorder()
	Handler(func() status.Snapshot { return status.Snapshot{} }, false).ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))

	body := recorder.Body.String()
	for _, expected := range []string{
		`<title>tailserve</title>`,
		"No Service is served right now.",
		`<a class="project" href="https://github.com/marcomontalbano/tailserve" target="_blank" rel="noopener">`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("the empty page is missing %q", expected)
		}
	}
}

func TestHandlerOnThisMachineLinksToLocalhost(t *testing.T) {
	snapshot := status.Snapshot{Rows: []status.Row{
		{Service: discovery.Service{Port: 5173, ProcessName: "node", Tool: "vite"}, State: status.Served, Detail: "https://m:5173"},
		{Service: discovery.Service{Port: 4321, ProcessName: "node", Tool: "astro dev"}, State: status.ServedOutsideTailserve, Detail: "https://m:8443"},
	}}
	recorder := httptest.NewRecorder()
	Handler(func() status.Snapshot { return snapshot }, true).ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))

	body := recorder.Body.String()
	for _, expected := range []string{`href="http://localhost:5173/"`, `href="http://localhost:4321/"`} {
		if !strings.Contains(body, expected) {
			t.Errorf("the page on this machine is missing %q", expected)
		}
	}
	if strings.Contains(body, "https://m:") {
		t.Error("the page on this machine links to a tailnet address")
	}
}

func TestHandlerExplainsTailscaleProblem(t *testing.T) {
	snapshot := status.Snapshot{
		TailscaleError: "Tailscale is disconnected. Connect from the Tailscale app, or run `tailscale up`",
		Rows: []status.Row{
			{Service: discovery.Service{Port: 5173, ProcessName: "node", Tool: "vite"}, State: status.NotServed, Detail: "Tailscale is disconnected"},
			{Service: discovery.Service{Port: 3000, ProcessName: "ruby"}, State: status.NotAllowed},
		},
	}

	for _, test := range []struct {
		name            string
		isOnThisMachine bool
		expected        []string
		unexpected      []string
	}{
		{
			name:            "on the tailnet",
			isOnThisMachine: false,
			expected: []string{
				`<p class="notice-title">Your dev servers are not on your tailnet</p>`,
				"<p>Tailscale is disconnected. Connect from the Tailscale app, or run <code>tailscale up</code>.</p>",
				`<div class="service">`,
			},
			unexpected: []string{`<a class="service"`, ":3000", `class="not-served"`, `class="is-not-served"`},
		},
		{
			name:            "on this machine",
			isOnThisMachine: true,
			expected:        []string{`<a class="service" href="http://localhost:5173/"`},
			unexpected:      []string{`class="is-not-served"`},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			Handler(func() status.Snapshot { return snapshot }, test.isOnThisMachine).ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))
			body := recorder.Body.String()
			for _, expected := range test.expected {
				if !strings.Contains(body, expected) {
					t.Errorf("the page is missing %q:\n%s", expected, body)
				}
			}
			for _, unexpected := range test.unexpected {
				if strings.Contains(body, unexpected) {
					t.Errorf("the page has %q, which it should not", unexpected)
				}
			}
		})
	}
}

func TestHandlerExplainsEachNotServedService(t *testing.T) {
	snapshot := status.Snapshot{Rows: []status.Row{
		{Service: discovery.Service{Port: 5173, ProcessName: "node", Tool: "vite"}, State: status.NotServed, Detail: "tailnet port 5173 is already used by another mapping"},
	}}
	recorder := httptest.NewRecorder()
	Handler(func() status.Snapshot { return snapshot }, false).ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))

	body := recorder.Body.String()
	if strings.Contains(body, `class="notice"`) {
		t.Error("the page shows the Tailscale notice while Tailscale is connected")
	}
	if expected := `<span class="not-served">tailnet port 5173 is already used by another mapping</span>`; !strings.Contains(body, expected) {
		t.Errorf("the page is missing %q:\n%s", expected, body)
	}
}

func TestWithCode(t *testing.T) {
	for text, want := range map[string]string{
		"run `tailscale up`": "run <code>tailscale up</code>",
		"<b> and `x` and `y": "&lt;b&gt; and <code>x</code> and `y",
		"no quotes at all":   "no quotes at all",
		"`a<b`":              "<code>a&lt;b</code>",
	} {
		if got := string(withCode(text)); got != want {
			t.Errorf("withCode(%q) = %q, want %q", text, got, want)
		}
	}
}

// removeRequest posts a Remove for pid and port the way the page's button does.
func removeRequest(handler http.Handler, query string, withHeader bool) *httptest.ResponseRecorder {
	request := httptest.NewRequest("POST", "/remove?"+query, nil)
	if withHeader {
		request.Header.Set(removeHeader, "1")
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestRemoveStopsOnlyTheListedPid(t *testing.T) {
	var stopped []int
	previous := terminate
	terminate = func(pid int) error { stopped = append(stopped, pid); return nil }
	defer func() { terminate = previous }()

	snapshot := status.Snapshot{Rows: []status.Row{
		{Service: discovery.Service{Port: 21300, PID: 4242, ProcessName: "python3.12"}, State: status.Served, Detail: "https://m:21300"},
		{Service: discovery.Service{Port: 21301, PID: 4343, ProcessName: "python3.12"}, State: status.Served, Detail: "https://m:21301"},
	}}
	handler := Handler(func() status.Snapshot { return snapshot }, false)

	for _, test := range []struct {
		name       string
		query      string
		withHeader bool
		wantStatus int
	}{
		{"listed pid and port", "pid=4242&port=21300", true, http.StatusNoContent},
		{"pid of another port", "pid=4242&port=21301", true, http.StatusNotFound},
		{"unlisted pid", "pid=1234&port=21300", true, http.StatusNotFound},
		{"init", "pid=1&port=21300", true, http.StatusBadRequest},
		{"not a number", "pid=x&port=21300", true, http.StatusBadRequest},
		{"no Dashboard header", "pid=4343&port=21301", false, http.StatusForbidden},
	} {
		if got := removeRequest(handler, test.query, test.withHeader).Code; got != test.wantStatus {
			t.Errorf("%s: status %d, want %d", test.name, got, test.wantStatus)
		}
	}
	if !slices.Equal(stopped, []int{4242}) {
		t.Errorf("stopped %v, want only [4242]", stopped)
	}
	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest("GET", "/remove?pid=4343&port=21301", nil))
	if get.Code != http.StatusForbidden || !slices.Equal(stopped, []int{4242}) {
		t.Errorf("a GET Remove gave %d and stopped %v", get.Code, stopped)
	}
}

func TestRemoveEndsARealProcess(t *testing.T) {
	process := exec.Command("sleep", "60")
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- process.Wait() }()
	defer process.Process.Kill()

	snapshot := status.Snapshot{Rows: []status.Row{{Service: discovery.Service{Port: 21300, PID: process.Process.Pid, ProcessName: "sleep"}, State: status.Served, Detail: "https://m:21300"}}}
	query := fmt.Sprintf("pid=%d&port=21300", process.Process.Pid)
	if got := removeRequest(Handler(func() status.Snapshot { return snapshot }, false), query, true).Code; got != http.StatusNoContent {
		t.Fatalf("Remove answered %d", got)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the process is still running after Remove")
	}
}
