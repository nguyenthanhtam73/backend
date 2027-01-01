package email

import (
	"os"
	"strings"
	"testing"
)

const testUnsub = "https://api.dadiary.test/email/unsubscribe?token=test"

func TestBuildWinbackTemplate_LayoutOrder(t *testing.T) {
	t.Parallel()
	for _, step := range []WinbackStep{WinbackD1, WinbackD3, WinbackD7} {
		tpl := BuildWinbackTemplate(step, "https://dadiary.vn/dang-nhap-nhanh?token=x", testUnsub)
		html := tpl.HTML
		text := tpl.Text

		greet := strings.Index(html, winbackGreeting)
		bodyStart := strings.Index(html[greet:], winbackStepBodyUnique(step))
		if bodyStart >= 0 {
			bodyStart += greet
		}
		btn := strings.Index(html[greet:], winbackButton)
		if btn >= 0 {
			btn += greet
		}
		hint := strings.Index(html[btn:], winbackHint)
		if hint >= 0 {
			hint += btn
		}
		why := strings.Index(html, winbackFooterWhy)
		unsub := strings.Index(html, "Hủy nhận tại đây")
		cardOpen := strings.Index(html, reminderCardBackground)
		if greet < 0 || bodyStart < 0 || btn < 0 || hint < 0 || why < 0 || unsub < 0 {
			t.Fatalf("step %d missing layout fragment", step)
		}
		if !(greet < bodyStart && bodyStart < btn && btn < hint && hint < why && why < unsub) {
			t.Fatalf("step %d HTML order wrong: greet=%d body=%d btn=%d hint=%d why=%d unsub=%d",
				step, greet, bodyStart, btn, hint, why, unsub)
		}
		if unsub < cardOpen {
			t.Fatal("unsubscribe must be inside card")
		}
		if strings.Contains(html[:cardOpen], "Hủy nhận tại đây") {
			t.Fatal("unsubscribe must not appear before card")
		}

		tg := strings.Index(text, winbackGreeting)
		tb := strings.Index(text, winbackStepBodyUnique(step))
		tbtn := strings.Index(text, winbackButton)
		th := strings.Index(text, winbackHint)
		tu := strings.Index(text, "Hủy nhận tại đây")
		if !(tg < tb && tb < tbtn && tbtn < th && th < tu) {
			t.Fatalf("step %d plain text order wrong", step)
		}
	}
}

func TestBuildWinbackTemplate_Preheader(t *testing.T) {
	tpl := BuildWinbackTemplate(WinbackD1, "https://x", testUnsub)
	want := "Hôm qua bạn ghé DaDiary, Bé Da vui lắm."
	if !strings.Contains(tpl.HTML, want) {
		t.Fatalf("preheader missing %q", want)
	}
}

func TestBuildWinbackTemplate_UnsubRequiredInProductionShape(t *testing.T) {
	tpl := BuildWinbackTemplate(WinbackD3, "https://x", testUnsub)
	if !strings.Contains(tpl.HTML, testUnsub) {
		t.Fatal("unsub href missing")
	}
}

func TestBuildWinbackTemplate_NoMascotByDefault(t *testing.T) {
	tpl := BuildWinbackTemplate(WinbackD1, "https://x", testUnsub)
	if strings.Contains(tpl.HTML, "<img") {
		t.Fatal("expected no mascot img when WinbackEmailMascotImageURL empty")
	}
	tpl2 := buildWinbackTemplate(WinbackD1, "https://x", testUnsub, "https://cdn.example/be-da.png")
	if !strings.Contains(tpl2.HTML, "be-da.png") {
		t.Fatal("mascot url should render when set")
	}
}

func TestBuildWinbackTemplate_BannedWords(t *testing.T) {
	t.Parallel()
	banned := []string{"hàng rào", "kỵ nhau", "Beta", "routine", "mày"}
	for _, step := range []WinbackStep{WinbackD1, WinbackD3, WinbackD7} {
		tpl := BuildWinbackTemplate(step, "https://dadiary.vn/dang-nhap-nhanh?token=x", testUnsub)
		for _, b := range banned {
			if strings.Contains(strings.ToLower(tpl.Text), b) || strings.Contains(strings.ToLower(tpl.HTML), b) {
				t.Fatalf("%d contains %q", step, b)
			}
		}
	}
}

func TestBuildWinbackTemplate_WriteArtifactPreviews(t *testing.T) {
	dir := t.TempDir()
	unsub := testUnsub
	d1 := BuildWinbackTemplate(WinbackD1, "https://dadiary.vn/dang-nhap-nhanh?token=preview1", unsub)
	if err := os.WriteFile(dir+"/winback-d1.html", []byte(d1.HTML), 0o644); err != nil {
		t.Fatal(err)
	}
	d3 := BuildWinbackTemplate(WinbackD3, "https://dadiary.vn/dang-nhap-nhanh?token=preview3", unsub)
	if err := os.WriteFile(dir+"/winback-d3.html", []byte(d3.HTML), 0o644); err != nil {
		t.Fatal(err)
	}
	d7 := BuildWinbackTemplate(WinbackD7, "https://dadiary.vn/dang-nhap-nhanh?token=preview7", unsub)
	if err := os.WriteFile(dir+"/winback-d7.html", []byte(d7.HTML), 0o644); err != nil {
		t.Fatal(err)
	}
}

func winbackStepBodyUnique(step WinbackStep) string {
	switch step {
	case WinbackD1:
		return "không cần đẹp"
	case WinbackD3:
		return "ngày đầu tiên"
	case WinbackD7:
		return "Bé Da vẫn ở đây"
	default:
		return ""
	}
}

// safeWinbackButtonAnchor finds the CTA link after the greeting block (skips preheader).
