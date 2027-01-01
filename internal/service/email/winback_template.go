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

	winbackGreeting  = "Chào bạn,"
	winbackButton    = "Chụp da hôm nay"
	winbackHint      = "Bấm nút là vào thẳng, không cần nhập mật khẩu. Nút dùng được trong 24 giờ."
	winbackFooterWhy = "Bạn nhận email này vì đã tạo tài khoản DaDiary."

	winbackButtonTextColor = "#134E4A"
	winbackCardMaxWidth    = "520px"
	winbackButtonHeightPx  = "56px"
)

// WinbackEmailMascotImageURL is optional hosted Bé Da artwork. Empty = no <img> in the mail.
const WinbackEmailMascotImageURL = ""

// BuildWinbackTemplate returns approved Vietnamese win-back copy and layout.
func BuildWinbackTemplate(step WinbackStep, loginURL, unsubURL string) Template {
	return buildWinbackTemplate(step, loginURL, unsubURL, WinbackEmailMascotImageURL)
}

func buildWinbackTemplate(step WinbackStep, loginURL, unsubURL, mascotImageURL string) Template {
	loginURL = strings.TrimSpace(loginURL)
	if loginURL == "" {
		loginURL = "https://dadiary.vn/dang-nhap-nhanh"
	}
	loginURL = withWinbackSrc(loginURL, step)
	unsub := strings.TrimSpace(unsubURL)
	mascotImageURL = strings.TrimSpace(mascotImageURL)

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

	preheader := winbackFirstSentence(body)

	textLines := []string{
		winbackGreeting,
		"",
		body,
		"",
		winbackButton + ": " + loginURL,
		"",
		winbackHint,
		"",
		reminderBrandSloganVI,
		winbackFooterWhy,
	}
	if unsub != "" {
		textLines = append(textLines, "Không muốn nhận email nữa? Hủy nhận tại đây: "+unsub)
	}
	text := strings.Join(textLines, "\n")

	safeGreeting := html.EscapeString(winbackGreeting)
	safeBody := html.EscapeString(body)
	safeButton := html.EscapeString(winbackButton)
	safeHint := html.EscapeString(winbackHint)
	safeCTA := html.EscapeString(loginURL)
	safeSlogan := html.EscapeString(reminderBrandSloganVI)
	safePre := html.EscapeString(preheader)

	mascotRow := ""
	if mascotImageURL != "" {
		mascotRow = fmt.Sprintf(`<tr><td align="center" style="%s"><img src="%s" alt="" width="120" style="display:block;max-width:120px;height:auto;border:0;"/></td></tr>`,
			reminderStyle("padding-top:16px;"),
			html.EscapeString(mascotImageURL),
		)
	}

	buttonRow := fmt.Sprintf(`<tr><td style="%s">
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="width:100%%;">
<tr><td align="center" bgcolor="%s" style="%s">
<a href="%s" style="%s">%s</a>
</td></tr></table>
</td></tr>`,
		reminderStyle("padding-top:28px;"),
		reminderButtonColor,
		reminderStyle("border-radius:999px;background:"+reminderButtonColor+";height:"+winbackButtonHeightPx+";"),
		safeCTA,
		reminderStyle("display:block;width:100%;box-sizing:border-box;padding:16px 24px;font-size:18px;font-weight:bold;line-height:24px;color:"+winbackButtonTextColor+";text-decoration:none;text-align:center;border-radius:999px;"),
		safeButton,
	)

	footerUnsub := ""
	if unsub != "" {
		footerUnsub = fmt.Sprintf(
			`<p style="%s">Không muốn nhận email nữa? <a href="%s" style="%s">Hủy nhận tại đây</a>.</p>`,
			reminderStyle("margin:8px 0 0;font-size:13px;color:"+reminderMutedColor+";line-height:1.5;"),
			html.EscapeString(unsub),
			reminderStyle("color:"+reminderMutedColor+";text-decoration:underline;"),
		)
	}

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="vi">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"></head>
<body style="%s">
  <div style="display:none!important;visibility:hidden;mso-hide:all;font-size:1px;line-height:1px;max-height:0;max-width:0;opacity:0;overflow:hidden;">%s</div>
  <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="%s">
    <tr><td align="center" style="%s">
      <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="%s">
        <tr><td style="%s">DADIARY</td></tr>
        %s
        <tr><td style="%s">%s</td></tr>
        <tr><td style="%s">%s</td></tr>
        %s
        <tr><td align="center" style="%s">%s</td></tr>
        <tr><td style="%s"><hr style="border:0;border-top:1px solid #E2E8F0;margin:0;"/></td></tr>
        <tr><td style="%s">
          <p style="%s">%s</p>
          <p style="%s">%s</p>
          %s
        </td></tr>
      </table>
    </td></tr>
  </table>
</body>
</html>`,
		reminderStyle("margin:0;padding:0;background:"+reminderPageBackground+";color:"+reminderBodyColor+";"),
		safePre,
		reminderStyle("background:"+reminderPageBackground+";padding:32px 16px;"),
		reminderStyle(""),
		reminderStyle("width:100%;max-width:"+winbackCardMaxWidth+";background:"+reminderCardBackground+";border-radius:16px;padding:32px 28px;"),
		reminderStyle("font-size:13px;letter-spacing:0.08em;text-transform:uppercase;color:"+reminderTitleColor+";"),
		mascotRow,
		reminderStyle("padding-top:20px;font-size:26px;line-height:1.35;color:"+reminderTitleColor+";"),
		safeGreeting,
		reminderStyle("padding-top:16px;font-size:18px;line-height:1.6;color:"+reminderBodyColor+";"),
		safeBody,
		buttonRow,
		reminderStyle("padding-top:14px;font-size:14px;line-height:1.5;color:"+reminderMutedColor+";"),
		safeHint,
		reminderStyle("padding-top:24px;padding-bottom:8px;"),
		reminderStyle("padding-top:4px;font-size:13px;color:"+reminderMutedColor+";line-height:1.5;text-align:left;"),
		reminderStyle("margin:0 0 8px;font-size:13px;color:"+reminderMutedColor+";line-height:1.5;"),
		safeSlogan,
		reminderStyle("margin:0;font-size:13px;color:"+reminderMutedColor+";line-height:1.5;"),
		html.EscapeString(winbackFooterWhy),
		footerUnsub,
	)

	return Template{Subject: subject, Text: text, HTML: htmlBody}
}

func winbackFirstSentence(body string) string {
	body = strings.TrimSpace(body)
	for _, sep := range []string{". ", "! ", "? "} {
		if i := strings.Index(body, sep); i >= 0 {
			return body[:i+1]
		}
	}
	if body != "" && strings.HasSuffix(body, ".") {
		return body
	}
	return body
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
