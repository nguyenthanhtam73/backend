package email

import (
	"fmt"
	"html"
	"net/url"
	"strings"
)

// WinbackStep is day 1, 3, or 7 after signup.
type WinbackStep int

const (
	WinbackD1 WinbackStep = 1
	WinbackD3 WinbackStep = 3
	WinbackD7 WinbackStep = 7

	reminderBrandSloganVI = "DaDiary — Nhật ký da · Trợ lý của riêng bạn"
)

// BuildWinbackTemplate returns approved Vietnamese win-back copy.
func BuildWinbackTemplate(step WinbackStep, loginURL, unsubURL string) Template {
	loginURL = strings.TrimSpace(loginURL)
	if loginURL == "" {
		loginURL = "https://dadiary.vn/dang-nhap-nhanh"
	}
	loginURL = withWinbackSrc(loginURL, step)
	unsub := strings.TrimSpace(unsubURL)

	var subject, body string
	switch step {
	case WinbackD1:
		subject = "Bé Da để dành chỗ cho bạn nè 🌱"
		body = "Hôm qua bạn ghé DaDiary, Bé Da vui lắm. Hôm nay bạn chụp một tấm ảnh da thôi, không cần đẹp, Bé Da xem giúp da bạn đang thế nào nhé."
	case WinbackD3:
		subject = "Da bạn mấy hôm nay sao rồi?"
		body = "Bé Da vẫn giữ sẵn nhật ký da cho bạn. Chụp một tấm hôm nay là có ngày đầu tiên, vài hôm sau nhìn lại sẽ thấy da thay đổi ra sao."
	case WinbackD7:
		subject = "Thư cuối từ Bé Da 💌"
		body = "Đây là thư nhắc cuối của Bé Da. Khi nào bạn muốn biết da mình đang thế nào, cứ mở DaDiary chụp một tấm nhé. Bé Da vẫn ở đây."
	default:
		subject = "DaDiary"
		body = ""
	}

	button := "Chụp da hôm nay"
	hint := "Bấm nút là vào thẳng, không cần nhập mật khẩu. Nút dùng được trong 24 giờ."

	text := strings.Join([]string{
		body,
		"",
		button + ": " + loginURL,
		"",
		hint,
		"",
		reminderBrandSloganVI,
		"Bạn nhận email này vì đã tạo tài khoản DaDiary.",
	}, "\n")
	if unsub != "" {
		text += "\nKhông muốn nhận email nữa? Hủy nhận tại đây: " + unsub
	}

	safeBody := html.EscapeString(body)
	safeButton := html.EscapeString(button)
	safeHint := html.EscapeString(hint)
	safeCTA := html.EscapeString(loginURL)
	safeSlogan := html.EscapeString(reminderBrandSloganVI)

	unsubHTML := ""
	if unsub != "" {
		unsubHTML = fmt.Sprintf(
			`<p style="%s">Không muốn nhận email nữa? <a href="%s" style="%s">Hủy nhận tại đây</a>.</p>`,
			reminderStyle("margin:16px 0 0;font-size:12px;color:"+reminderMutedColor+";line-height:1.5;"),
			html.EscapeString(unsub),
			reminderStyle("color:"+reminderMutedColor+";"),
		)
	}

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="vi">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"></head>
<body style="%s">
  <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="%s">
    <tr><td align="center" style="%s">
      <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="%s">
        <tr><td style="%s">DaDiary</td></tr>
        <tr><td style="%s">%s</td></tr>
        <tr><td style="%s">
          <a href="%s" style="%s">%s</a>
        </td></tr>
        <tr><td style="%s">%s</td></tr>
        <tr><td style="%s">%s</td></tr>
        <tr><td style="%s">Bạn nhận email này vì đã tạo tài khoản DaDiary.</td></tr>
        %s
      </table>
    </td></tr>
  </table>
</body>
</html>`,
		reminderStyle("margin:0;padding:0;background:"+reminderPageBackground+";color:"+reminderBodyColor+";"),
		reminderStyle("background:"+reminderPageBackground+";padding:32px 16px;"),
		reminderStyle(""),
		reminderStyle("max-width:520px;background:"+reminderCardBackground+";border-radius:16px;padding:32px 28px;"),
		reminderStyle("font-size:13px;letter-spacing:0.08em;text-transform:uppercase;color:"+reminderTitleColor+";"),
		reminderStyle("padding-top:16px;font-size:16px;line-height:1.6;color:"+reminderBodyColor+";"),
		safeBody,
		reminderStyle("padding-top:28px;"),
		safeCTA,
		reminderStyle("display:inline-block;background:"+reminderButtonColor+";color:"+reminderButtonText+";text-decoration:none;padding:12px 22px;border-radius:999px;font-size:15px;"),
		safeButton,
		reminderStyle("padding-top:12px;font-size:13px;color:"+reminderMutedColor+";line-height:1.5;"),
		safeHint,
		reminderStyle("padding-top:24px;font-size:12px;color:"+reminderMutedColor+";line-height:1.5;"),
		safeSlogan,
		reminderStyle("padding-top:12px;font-size:12px;color:"+reminderMutedColor+";line-height:1.5;"),
		unsubHTML,
	)

	return Template{Subject: subject, Text: text, HTML: htmlBody}
}

func withWinbackSrc(raw string, step WinbackStep) string {
	src := fmt.Sprintf("email_winback_d%d", step)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		if strings.Contains(raw, "?") {
			return raw + "&src=" + src
		}
		return raw + "?src=" + src
	}
	q := u.Query()
	q.Set("src", src)
	u.RawQuery = q.Encode()
	return u.String()
}