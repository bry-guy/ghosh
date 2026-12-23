package main

import "testing"

func TestConfig(t *testing.T) {
	const example = `# comment
Host devbox *.agents
  OnWindowClose keep

Host * !never
  OnWindowClose end
`
	for _, c := range []struct {
		text, host string
		keep, ok   bool
	}{
		{"", "h", false, true},
		{example, "devbox", true, true},
		{example, "me@DevBox", true, true},
		{example, "one.agents", true, true},
		{example, "other", false, true},
		{"OnWindowClose keep\nHost h\nOnWindowClose end\n", "h", true, true}, // the first counts
		{"Host * !h\nOnWindowClose keep\n", "h", false, true},
		{"Host * !h\nOnWindowClose keep\n", "other", true, true},
		{"onwindowclose=keep # why not\r\n", "h", true, true},
		{"Host 10.0.0.?\nOnWindowClose keep", "10.0.0.7", true, true},
		{"Host", "h", false, false},
		{"Host [", "h", false, false},
		{"OnWindowClose", "h", false, false},
		{"Host other\nOnWindowClose maybe", "h", false, false},
		{"OnWindowClsoe keep", "h", false, false},
	} {
		s, err := parseConfig(c.text, c.host)
		if (err == nil) != c.ok || c.ok && s.keep != c.keep {
			t.Errorf("%q for %s: keep %v, error %v", c.text, c.host, s.keep, err)
		}
	}
}
