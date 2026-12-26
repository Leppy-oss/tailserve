package allowlist

import "testing"

func portRange(t *testing.T, text string) *PortRange {
	t.Helper()
	r, err := ParsePortRange(text)
	if err != nil {
		t.Fatal(err)
	}
	return &r
}

func TestParsePortRange(t *testing.T) {
	valid := map[string]PortRange{
		"5173":      {5173, 5173},
		"5173-5199": {5173, 5199},
		" 1 - 2 ":   {1, 2},
	}
	for text, want := range valid {
		got, err := ParsePortRange(text)
		if err != nil || got != want {
			t.Errorf("ParsePortRange(%q) = %v, %v; want %v", text, got, err, want)
		}
	}

	for _, text := range []string{"", "0", "65536", "http", "5199-5173", "1-2-3"} {
		if _, err := ParsePortRange(text); err == nil {
			t.Errorf("ParsePortRange(%q) accepted an invalid range", text)
		}
	}
}

func TestDecide(t *testing.T) {
	list := New([]Rule{
		{Port: portRange(t, "5173-5199")},
		{Process: "node"},
		{Process: "python3", Port: portRange(t, "8000")},
		{Port: portRange(t, "5432")},
	}, []uint16{4000})

	tests := []struct {
		name        string
		port        uint16
		processName string
		want        Verdict
	}{
		{"port inside an allowed range", 5180, "bun", Allowed},
		{"any port of an allowed process", 3000, "node", Allowed},
		{"process and port must both match", 8000, "python3", Allowed},
		{"process name ignores case", 8000, "PYTHON3", Allowed},
		{"process matches but port does not", 8001, "python3", NotAllowed},
		{"nothing matches", 3000, "ruby", NotAllowed},
		{"process rule does not unlock a locked port", 9229, "node", Locked},
		{"port added to the locked ports", 4000, "node", Locked},
		{"exact port rule unlocks a locked port", 5432, "postgres", Allowed},
		{"dashboard port is reserved even when a rule matches", 443, "node", Reserved},
		{"dashboard redirect port is reserved too", 80, "node", Reserved},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decision := list.Decide(test.port, test.processName)
			if decision.Verdict != test.want {
				t.Errorf("Decide(%d, %q) = %+v, want verdict %d", test.port, test.processName, decision, test.want)
			}
		})
	}
}

func TestRangeDoesNotUnlockLockedPort(t *testing.T) {
	list := New([]Rule{{Port: portRange(t, "9000-9999")}}, nil)
	if decision := list.Decide(9229, "node"); decision.Verdict != Locked {
		t.Errorf("Decide(9229) = %+v, want Locked", decision)
	}
}

func TestExcludedFoldersBeatRules(t *testing.T) {
	list := New([]Rule{{Process: "node"}}, nil)
	list.ExcludedFolders = []string{"/home/me/.treehouse", "/srv/agents"}

	tests := []struct {
		name   string
		folder string
		want   Verdict
	}{
		{"inside an excluded folder", "/home/me/.treehouse/repo-1a2b/3/repo", Excluded},
		{"the excluded folder itself", "/home/me/.treehouse", Excluded},
		{"second excluded folder", "/srv/agents/x", Excluded},
		{"sibling sharing the name prefix", "/home/me/.treehouse-old/repo", Allowed},
		{"normal checkout", "/home/me/code/app", Allowed},
		{"unknown folder", "", Allowed},
		{"unclean folder is cleaned", "/home/me/code/../.treehouse/x", Excluded},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decision := list.DecideIn(3919, "node", test.folder)
			if decision.Verdict != test.want {
				t.Errorf("DecideIn(%q) = %+v, want verdict %d", test.folder, decision, test.want)
			}
			if test.want == Excluded && decision.Reason != ExcludedReason {
				t.Errorf("DecideIn(%q) reason = %q, want %q", test.folder, decision.Reason, ExcludedReason)
			}
		})
	}

	if decision := list.DecideIn(443, "node", "/home/me/.treehouse/x"); decision.Verdict != Reserved {
		t.Errorf("a Dashboard port stays Reserved, got %+v", decision)
	}
}

func TestNewExcludesTreehouseByDefault(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	list := New([]Rule{{Process: "node"}}, nil)
	if decision := list.DecideIn(3919, "node", "/home/me/.treehouse/a/b"); decision.Verdict != Excluded {
		t.Errorf("DecideIn() under ~/.treehouse = %+v, want Excluded", decision)
	}
}

func TestParseExcludedFolder(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	valid := map[string]string{
		"~/.treehouse":    "/home/me/.treehouse",
		"~/.treehouse/":   "/home/me/.treehouse",
		"~":               "/home/me",
		"/srv/agents//x/": "/srv/agents/x",
		" /srv/a ":        "/srv/a",
	}
	for text, want := range valid {
		got, err := ParseExcludedFolder(text)
		if err != nil || got != want {
			t.Errorf("ParseExcludedFolder(%q) = %q, %v; want %q", text, got, err, want)
		}
	}
	for _, text := range []string{"", "relative/dir", "~other/dir", "/"} {
		if got, err := ParseExcludedFolder(text); err == nil {
			t.Errorf("ParseExcludedFolder(%q) = %q, want an error", text, got)
		}
	}
}
