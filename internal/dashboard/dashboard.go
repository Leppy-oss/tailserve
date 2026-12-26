// Package dashboard renders the page that links to every reachable Service.
package dashboard

import (
	"cmp"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/marcomontalbano/tailserve/internal/discovery"
	"github.com/marcomontalbano/tailserve/internal/status"
)

//go:embed dashboard.html
var pageSource string

var page = template.Must(template.New("dashboard").Funcs(template.FuncMap{"withCode": withCode}).Parse(pageSource))

// servicesGroupName titles the one group the Dashboard lists every Service in.
const servicesGroupName = "Services"

// pageData is what the Dashboard template renders.
type pageData struct {
	// TailscaleProblem says why Tailscale is not connected, such as "Tailscale is disconnected. Connect …"; empty when it is.
	TailscaleProblem string
	Groups           []group
}

// group is a titled list of Services.
type group struct {
	Name  string
	Links []link
}

// link is one Service on the Dashboard.
type link struct {
	Port uint16
	// PID is the process the Remove button stops.
	PID int
	// Name is the served page title, else the script the process runs, else the Repository name, else the folder name, else "<tool> on <port>".
	Name string
	// Location is the path inside the Repository, "/ (repo root)" at its root, or the folder outside any Repository.
	Location string
	// Tool is what the Service runs, such as "astro dev", or its Process name.
	Tool string
	// Folder is the full working folder with "~" for the home folder, which orders the links; empty when unknown.
	Folder string
	// URL opens the Service; empty for a Service that is not on the tailnet, on the tailnet Dashboard.
	URL string
	// RepositoryURL is the web page of the Repository; empty when it has no remote.
	RepositoryURL string
	// RepositoryHost is the host of RepositoryURL, such as "github.com", for the button's label.
	RepositoryHost string
	// RepositoryFullName is "<owner>/<name>" of the Repository, for the button's label.
	RepositoryFullName string
	// IsOutsideTailserve marks a Service that someone else made reachable.
	IsOutsideTailserve bool
	// NotServedReason says why tailserve could not put this allowed Service on the tailnet;
	// empty when it is served, or when the Tailscale problem notice already explains it.
	NotServedReason string
}

// Handler serves the Dashboard for the Snapshot that currentSnapshot returns at each request.
// When isOnThisMachine, the page links each Service at localhost instead of its tailnet address.
func Handler(currentSnapshot func() status.Snapshot, isOnThisMachine bool) http.Handler {
	titles := newTitleCache()
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path == removePath {
			removeService(w, request, currentSnapshot())
			return
		}
		if request.URL.Path != "/" {
			http.NotFound(w, request)
			return
		}
		snapshot := currentSnapshot()
		links := dashboardLinks(snapshot.Rows, isOnThisMachine, snapshot.TailscaleError != "", titles.lookup)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, pageData{TailscaleProblem: snapshot.TailscaleError, Groups: singleGroup(links)})
	})
}

// removePath is the endpoint behind each row's Remove button.
const removePath = "/remove"

// removeHeader must be sent with a Remove request. A page on another origin cannot add it
// without a CORS preflight, which the Dashboard never answers, so it cannot forge a Remove.
const removeHeader = "X-Tailserve-Remove"

// terminate stops the process pid; tests replace it.
var terminate = func(pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return process.Signal(syscall.SIGTERM)
}

// removeService stops the one process named by the pid and port query values, and only
// when snapshot still lists a Service with exactly that pair, so a stale or made-up
// PID, or one the OS has since given to another process on another port, is refused.
func removeService(w http.ResponseWriter, request *http.Request, snapshot status.Snapshot) {
	if request.Method != http.MethodPost || request.Header.Get(removeHeader) != "1" {
		http.Error(w, "Remove needs a POST from the Dashboard", http.StatusForbidden)
		return
	}
	pid, pidErr := strconv.Atoi(request.URL.Query().Get("pid"))
	port, portErr := strconv.ParseUint(request.URL.Query().Get("port"), 10, 16)
	if pidErr != nil || portErr != nil || pid <= 1 || pid == os.Getpid() {
		http.Error(w, "Remove needs the pid and port of a listed Service", http.StatusBadRequest)
		return
	}
	listed := slices.ContainsFunc(snapshot.Rows, func(row status.Row) bool {
		return row.Service.PID == pid && row.Service.Port == uint16(port)
	})
	if !listed {
		http.Error(w, "No listed Service has that pid and port", http.StatusNotFound)
		return
	}
	if err := terminate(pid); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dashboardLinks lists the Served Services of rows, and the allowed ones that are
// NotServed, sorted by folder and then port so the Services of one Repository sit
// together. When isOnThisMachine, each link opens the Service at localhost instead
// of its tailnet address, which works even for a NotServed one. hasTailscaleProblem
// leaves out the reason of NotServed links, since the page explains it once.
// titleOf returns the served page title of a Service, or "" when it has none.
func dashboardLinks(rows []status.Row, isOnThisMachine, hasTailscaleProblem bool, titleOf func(discovery.Service) string) []link {
	var links []link
	for _, row := range rows {
		if row.State != status.Served && row.State != status.ServedOutsideTailserve && row.State != status.NotServed {
			continue
		}
		service := row.Service
		serviceLink := link{
			Port:               service.Port,
			PID:                service.PID,
			Name:               cmp.Or(service.FolderName(), fmt.Sprintf("%s on %d", service.ToolName(), service.Port)),
			Location:           service.ShortFolder(),
			Tool:               service.ToolName(),
			Folder:             service.ShortFolder(),
			URL:                row.Detail,
			IsOutsideTailserve: row.State == status.ServedOutsideTailserve,
		}
		if row.State == status.NotServed {
			serviceLink.URL = ""
			if !hasTailscaleProblem {
				serviceLink.NotServedReason = row.Detail
			}
		}
		if isOnThisMachine {
			serviceLink.URL = fmt.Sprintf("http://localhost:%d/", service.Port)
		}
		if repository := service.Repository; repository != nil {
			serviceLink.Name = repository.Name
			serviceLink.Location = cmp.Or(service.PathInRepository(), "/ (repo root)")
			if repository.WebURL != "" {
				serviceLink.RepositoryURL = repository.WebURL
				serviceLink.RepositoryFullName = repository.Owner + "/" + repository.Name
				if repositoryURL, err := url.Parse(repository.WebURL); err == nil {
					serviceLink.RepositoryHost = repositoryURL.Host
				}
			}
		}
		serviceLink.Name = cmp.Or(titleOf(service), service.Script, serviceLink.Name)
		links = append(links, serviceLink)
	}

	slices.SortFunc(links, func(a, b link) int {
		// Services with an unknown folder go last.
		if (a.Folder == "") != (b.Folder == "") {
			if a.Folder == "" {
				return 1
			}
			return -1
		}
		return cmp.Or(
			cmp.Compare(a.Folder, b.Folder),
			cmp.Compare(a.Port, b.Port),
		)
	})
	return links
}

// singleGroup lists every link in one group, in the order given.
func singleGroup(links []link) []group {
	if len(links) == 0 {
		return nil
	}
	return []group{{Name: servicesGroupName, Links: links}}
}

// withCode escapes text for the page, turning each `quoted` part into a <code>
// element, as tailserve's messages quote the commands to run.
func withCode(text string) template.HTML {
	parts := strings.Split(text, "`")
	var html strings.Builder
	for index, part := range parts {
		escaped := template.HTMLEscapeString(part)
		switch {
		case index%2 == 0:
			html.WriteString(escaped)
		case index == len(parts)-1:
			// A backtick without its closing one stays as it is.
			html.WriteString("`" + escaped)
		default:
			html.WriteString("<code>" + escaped + "</code>")
		}
	}
	return template.HTML(html.String())
}
