// Package allowlist decides which Services tailserve may serve, and why.
package allowlist

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DashboardPort is the tailnet port of the Dashboard, served over HTTPS, so no Service is ever served on it.
const DashboardPort uint16 = 443

// DashboardRedirectPort is the tailnet port that redirects plain HTTP to the Dashboard, so no Service is ever served on it either.
const DashboardRedirectPort uint16 = 80

// ReservedPortReason says why port is reserved for the Dashboard, or returns "" when it is not.
func ReservedPortReason(port uint16) string {
	switch port {
	case DashboardPort:
		return fmt.Sprintf("port %d is reserved for the Dashboard", DashboardPort)
	case DashboardRedirectPort:
		return fmt.Sprintf("port %d is reserved to redirect to the Dashboard", DashboardRedirectPort)
	}
	return ""
}

// DefaultLockedPorts are locked on every machine: remote access, file sharing,
// debuggers and databases, which would hand out control or data if served.
var DefaultLockedPorts = []uint16{22, 139, 445, 548, 2345, 3306, 3389, 5432, 5900, 6379, 9229, 27017}

// DefaultExcludedFolderNames are the folders, relative to the home folder, whose
// processes are never served: the disposable worktrees that coding agents run test servers in.
var DefaultExcludedFolderNames = []string{".treehouse"}

// ExcludedReason is the reason `tailserve status` shows for a Service run from an excluded folder.
const ExcludedReason = "agent worktree, not served"

// DefaultExcludedFolders returns DefaultExcludedFolderNames inside the home folder, or nothing when it is unknown.
func DefaultExcludedFolders() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	folders := make([]string, 0, len(DefaultExcludedFolderNames))
	for _, name := range DefaultExcludedFolderNames {
		folders = append(folders, filepath.Join(home, name))
	}
	return folders
}

// ParseExcludedFolder reads an absolute folder, or one starting with "~" for the home folder, into a clean absolute path.
func ParseExcludedFolder(text string) (string, error) {
	folder := strings.TrimSpace(text)
	if folder == "~" || strings.HasPrefix(folder, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", fmt.Errorf("invalid excluded folder %q: the home folder is unknown", text)
		}
		folder = filepath.Join(home, folder[1:])
	}
	if !filepath.IsAbs(folder) {
		return "", fmt.Errorf("invalid excluded folder %q: not an absolute path or a path starting with ~/", text)
	}
	folder = filepath.Clean(folder)
	if folder == string(filepath.Separator) {
		return "", errors.New(`invalid excluded folder "/": it would exclude every Service`)
	}
	return folder, nil
}

// PortRange is an inclusive range of TCP ports; a single port has First == Last.
type PortRange struct {
	First, Last uint16
}

// ParsePortRange reads "5173" or "5173-5199".
func ParsePortRange(text string) (PortRange, error) {
	firstText, lastText, isRange := strings.Cut(text, "-")
	if !isRange {
		lastText = firstText
	}
	first, err := parsePort(firstText)
	if err != nil {
		return PortRange{}, fmt.Errorf("invalid port range %q: %w", text, err)
	}
	last, err := parsePort(lastText)
	if err != nil {
		return PortRange{}, fmt.Errorf("invalid port range %q: %w", text, err)
	}
	if first > last {
		return PortRange{}, fmt.Errorf("invalid port range %q: %d is greater than %d", text, first, last)
	}
	return PortRange{First: first, Last: last}, nil
}

func parsePort(text string) (uint16, error) {
	port, err := strconv.ParseUint(strings.TrimSpace(text), 10, 16)
	if err != nil || port == 0 {
		return 0, fmt.Errorf("%q is not a port between 1 and 65535", text)
	}
	return uint16(port), nil
}

// Contains reports whether port is inside the range.
func (r PortRange) Contains(port uint16) bool {
	return r.First <= port && port <= r.Last
}

// IsSinglePort reports whether the range names exactly one port.
func (r PortRange) IsSinglePort() bool {
	return r.First == r.Last
}

func (r PortRange) String() string {
	if r.IsSinglePort() {
		return strconv.Itoa(int(r.First))
	}
	return fmt.Sprintf("%d-%d", r.First, r.Last)
}

// Rule is one entry of the Allowlist. A nil Port matches any port and an empty
// Process matches any Process name, ignoring case; at least one of the two is set.
type Rule struct {
	Port    *PortRange
	Process string
	Note    string
}

// Matches reports whether the Service on port, run by processName, satisfies the Rule.
func (r Rule) Matches(port uint16, processName string) bool {
	if r.Port != nil && !r.Port.Contains(port) {
		return false
	}
	// Ignoring case lets `python` match the `Python` that macOS reports.
	return r.Process == "" || strings.EqualFold(r.Process, processName)
}

// NamesExactPort reports whether the Rule names port on its own, which is the only way to unlock a Locked port.
func (r Rule) NamesExactPort(port uint16) bool {
	return r.Port != nil && r.Port.IsSinglePort() && r.Port.First == port
}

func (r Rule) String() string {
	var parts []string
	if r.Port != nil {
		parts = append(parts, "port "+r.Port.String())
	}
	if r.Process != "" {
		parts = append(parts, "process "+r.Process)
	}
	return strings.Join(parts, ", ")
}

// Allowlist is the set of Rules plus the Locked ports they have to respect.
type Allowlist struct {
	Rules []Rule
	// LockedPorts holds DefaultLockedPorts and the ports the config adds to them.
	LockedPorts map[uint16]bool
	// ExcludedFolders are clean absolute paths: a Service whose working folder is
	// inside one is never served, whatever the Rules say.
	ExcludedFolders []string
}

// New builds an Allowlist whose Locked ports are the defaults plus extraLockedPorts,
// and whose excluded folders are DefaultExcludedFolders.
func New(rules []Rule, extraLockedPorts []uint16) Allowlist {
	lockedPorts := map[uint16]bool{}
	for _, port := range DefaultLockedPorts {
		lockedPorts[port] = true
	}
	for _, port := range extraLockedPorts {
		lockedPorts[port] = true
	}
	return Allowlist{Rules: rules, LockedPorts: lockedPorts, ExcludedFolders: DefaultExcludedFolders()}
}

// Verdict is the outcome of checking a Service against the Allowlist.
type Verdict int

const (
	// Allowed means a Rule matches and nothing stops the Service from being served.
	Allowed Verdict = iota
	// NotAllowed means no Rule matches the Service.
	NotAllowed
	// Locked means a Rule matches, but the port is Locked and no Rule names it exactly.
	Locked
	// Reserved means the Dashboard uses the port.
	Reserved
	// Excluded means the Service runs from an excluded folder, so no Rule can serve it.
	Excluded
)

// Decision is a Verdict with the reason a person reads in `tailserve status`.
type Decision struct {
	Verdict Verdict
	Reason  string
}

// IsExcluded reports whether folder is one of the ExcludedFolders or inside one.
// An unknown (empty) folder is never excluded.
func (a Allowlist) IsExcluded(folder string) bool {
	if folder == "" {
		return false
	}
	folder = filepath.Clean(folder)
	for _, excluded := range a.ExcludedFolders {
		if folder == excluded || strings.HasPrefix(folder, strings.TrimSuffix(excluded, string(filepath.Separator))+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// Decide checks the Service on port, run by processName from an unknown folder, against the Allowlist.
func (a Allowlist) Decide(port uint16, processName string) Decision {
	return a.DecideIn(port, processName, "")
}

// DecideIn checks the Service on port, run by processName from folder, against the Allowlist.
func (a Allowlist) DecideIn(port uint16, processName, folder string) Decision {
	if reason := ReservedPortReason(port); reason != "" {
		return Decision{Verdict: Reserved, Reason: reason}
	}
	if a.IsExcluded(folder) {
		return Decision{Verdict: Excluded, Reason: ExcludedReason}
	}

	var matchingRules []Rule
	for _, rule := range a.Rules {
		if rule.Matches(port, processName) {
			matchingRules = append(matchingRules, rule)
		}
	}
	if len(matchingRules) == 0 {
		return Decision{Verdict: NotAllowed, Reason: "no Rule matches"}
	}

	if a.LockedPorts[port] {
		for _, rule := range matchingRules {
			if rule.NamesExactPort(port) {
				return Decision{Verdict: Allowed, Reason: "allowed by Rule " + rule.String()}
			}
		}
		return Decision{Verdict: Locked, Reason: fmt.Sprintf("port %d is locked: only a Rule naming exactly this port serves it", port)}
	}
	return Decision{Verdict: Allowed, Reason: "allowed by Rule " + matchingRules[0].String()}
}
