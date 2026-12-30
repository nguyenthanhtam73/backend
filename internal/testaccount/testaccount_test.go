package testaccount

import "testing"

func TestIsTestAccount(t *testing.T) {
	for email, want := range map[string]struct{ domain, account bool }{
		"an@gmail.com":                {false, false},
		"qa-an@dadiary.vn":            {false, false},
		"an+skincare@gmail.com":       {false, false},
		"QA@Example.COM":              {true, true},
		"a@mail.example.org":          {true, true},
		"a@dadiary.test":              {true, true},
		"a@test.com":                  {true, true},
		"broken":                      {true, true},
		"eval+NoLabel1003@gmail.com":  {false, true},
		"x+goalacne1003@gmail.com":    {false, true},
		"x+fe53test1003@gmail.com":    {false, true},
		"x+dadiarytest0925@gmail.com": {false, true},
	} {
		if got := IsTestDomain(email); got != want.domain {
			t.Errorf("IsTestDomain(%q)=%v", email, got)
		}
		if got := IsTestAccount(email); got != want.account {
			t.Errorf("IsTestAccount(%q)=%v", email, got)
		}
	}
}
