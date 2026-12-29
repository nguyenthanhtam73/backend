package email

import (
	"os"
	"strings"
	"testing"
)

func TestBuildCodeTemplate(t *testing.T) {
	const code = "048213"
	cases := []struct {
		kind    CodeKind
		locale  string
		subject string
		phrases []string
	}{
		{CodeKindLogin, "", "Mã đăng nhập DaDiary của bạn", []string{"10 phút", "Nếu bạn không yêu cầu mã này"}},
		{CodeKindReset, "vi-VN", "Mã đặt lại mật khẩu DaDiary", []string{"10 phút", "Mật khẩu của bạn vẫn giữ nguyên"}},
		{CodeKindLogin, "en", "Your DaDiary sign-in code", []string{"10 minutes", "If you did not ask for this code"}},
		{CodeKindReset, "EN-us", "Your DaDiary password reset code", []string{"10 minutes", "Your password has not changed"}},
	}
	for _, tc := range cases {
		tpl := BuildCodeTemplate(tc.kind, tc.locale, code, 10)
		if tpl.Subject != tc.subject || strings.Contains(tpl.Subject, code) {
			t.Fatalf("subject %q", tpl.Subject)
		}
		for _, phrase := range tc.phrases {
			if !strings.Contains(tpl.Text, phrase) || !strings.Contains(tpl.HTML, phrase) {
				t.Fatalf("%s %s: missing %q", tc.kind, tc.locale, phrase)
			}
		}
		if !strings.Contains(tpl.Text, "\n"+code+"\n") {
			t.Fatalf("text code is not on its own line:\n%s", tpl.Text)
		}
		if !strings.Contains(tpl.HTML, ">"+code+"</div>") || !strings.Contains(tpl.HTML, `name="viewport"`) {
			t.Fatal("html lacks the unbroken code or the viewport tag")
		}
		// Nothing that needs a fetch or a click: fewer spam signals, and the
		// code works inside in-app browsers.
		for _, banned := range []string{"<img", "<a ", "http://", "https://", "<script", "!important"} {
			if strings.Contains(tpl.HTML, banned) {
				t.Fatalf("html contains %q", banned)
			}
		}
		if dir := os.Getenv("DADIARY_EMAIL_PREVIEW_DIR"); dir != "" {
			lang := codeLocale(tc.locale)
			path := dir + "/email-" + string(tc.kind) + "-" + lang + ".html"
			if err := os.WriteFile(path, []byte(tpl.HTML), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
