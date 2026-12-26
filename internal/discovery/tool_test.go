package discovery

import "testing"

func TestScriptOf(t *testing.T) {
	for _, test := range []struct {
		arguments []string
		want      string
	}{
		{[]string{"python3", "-u", "/srv/app/server.py", "--port", "8000"}, "server.py"},
		{[]string{"node", "/home/me/site/serve.mjs"}, "serve.mjs"},
		{[]string{"python3", "-m", "http.server", "8000"}, ""},
		{[]string{"/usr/bin/tailserve", "start"}, ""},
	} {
		if got := scriptOf(test.arguments); got != test.want {
			t.Errorf("scriptOf(%q) = %q, want %q", test.arguments, got, test.want)
		}
	}
}
