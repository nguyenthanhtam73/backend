package email

import (
	"fmt"
	"html"
	"strings"
)

// CodeKind selects the copy of an emailed one-time code.
type CodeKind string

const (
	CodeKindLogin CodeKind = "login"
	CodeKindReset CodeKind = "reset"
)

type codeCopy struct {
	subject   string
	preheader string // %s is the code
	title     string
	intro     string
	copyHint  string
	expiry    string // %d is minutes
	ignore    string
	safety    string
	footer    string
}

var codeCopies = map[string]map[CodeKind]codeCopy{
	"vi": {
		CodeKindLogin: {
			subject:   "Mã đăng nhập DaDiary của bạn",
			preheader: "Mã đăng nhập: %s",
			title:     "Mã đăng nhập của bạn",
			intro:     "Nhập mã này vào trang DaDiary đang mở để đăng nhập.",
			copyHint:  "Chạm và giữ mã để sao chép.",
			expiry:    "Mã dùng được một lần, hết hạn sau %d phút.",
			ignore:    "Nếu bạn không yêu cầu mã này, bạn cứ bỏ qua email. Không có mã thì không ai đăng nhập được.",
			safety:    "DaDiary không bao giờ hỏi bạn mã này.",
			footer:    "DaDiary — Nhật ký da · Trợ lý của riêng bạn",
		},
		CodeKindReset: {
			subject:   "Mã đặt lại mật khẩu DaDiary",
			preheader: "Mã đặt lại mật khẩu: %s",
			title:     "Đặt lại mật khẩu",
			intro:     "Nhập mã này vào trang DaDiary đang mở, rồi chọn mật khẩu mới.",
			copyHint:  "Chạm và giữ mã để sao chép.",
			expiry:    "Mã dùng được một lần, hết hạn sau %d phút.",
			ignore:    "Nếu bạn không yêu cầu đặt lại mật khẩu, bạn cứ bỏ qua email. Mật khẩu của bạn vẫn giữ nguyên.",
			safety:    "DaDiary không bao giờ hỏi bạn mã này.",
			footer:    "DaDiary — Nhật ký da · Trợ lý của riêng bạn",
		},
	},
	"en": {
		CodeKindLogin: {
			subject:   "Your DaDiary sign-in code",
			preheader: "Sign-in code: %s",
			title:     "Your sign-in code",
			intro:     "Enter this code on the DaDiary page you have open to sign in.",
			copyHint:  "Touch and hold the code to copy it.",
			expiry:    "The code expires in %d minutes and works once.",
			ignore:    "If you did not ask for this code, you can ignore this email. Nobody can sign in without the code.",
			safety:    "DaDiary will never message or call you to ask for it.",
			footer:    "DaDiary — Skin diary · Your own assistant",
		},
		CodeKindReset: {
			subject:   "Your DaDiary password reset code",
			preheader: "Password reset code: %s",
			title:     "Reset your password",
			intro:     "Enter this code on the DaDiary page you have open, then choose a new password.",
			copyHint:  "Touch and hold the code to copy it.",
			expiry:    "The code expires in %d minutes and works once.",
			ignore:    "If you did not ask to reset your password, you can ignore this email. Your password has not changed.",
			safety:    "DaDiary will never message or call you to ask for it.",
			footer:    "DaDiary — Skin diary · Your own assistant",
		},
	},
}

// codeLocale maps a client locale to a supported one. Vietnamese is the default.
func codeLocale(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	if l == "en" || strings.HasPrefix(l, "en-") || strings.HasPrefix(l, "en_") {
		return "en"
	}
	return "vi"
}

// BuildCodeTemplate renders the one-time code email. No images or links, and
// the code stays out of the subject so it is not copied into send logs.
func BuildCodeTemplate(kind CodeKind, locale, code string, ttlMinutes int) Template {
	lang := codeLocale(locale)
	if kind != CodeKindReset {
		kind = CodeKindLogin
	}
	c := codeCopies[lang][kind]
	expiry := fmt.Sprintf(c.expiry, ttlMinutes)

	text := strings.Join([]string{
		c.title,
		"",
		c.intro,
		"",
		code,
		"",
		expiry,
		"",
		c.ignore,
		c.safety,
		"",
		c.footer,
	}, "\n")

	paragraph := func(size, color, padding, body string) string {
		return fmt.Sprintf(`<tr><td style="%s">%s</td></tr>`,
			reminderStyle("padding:"+padding+";font-size:"+size+";line-height:1.6;color:"+color+";"),
			html.EscapeString(body))
	}
	codeStyle := "font-family:'SF Mono',Menlo,Consolas,'Courier New',monospace;font-size:40px;line-height:1.2;" +
		"font-weight:700;letter-spacing:8px;padding-left:8px;color:" + reminderTitleColor + ";" +
		"-webkit-user-select:all;user-select:all;"

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light">
<meta name="supported-color-schemes" content="light">
<meta name="format-detection" content="telephone=no,date=no,address=no">
<title>%s</title>
</head>
<body style="%s">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;">%s</div>
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="%s">
<tr><td align="center" style="padding:24px 12px;">
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="max-width:480px;">
<tr><td style="%s">DaDiary</td></tr>
<tr><td style="%s">
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0">
<tr><td style="%s">%s</td></tr>
%s
<tr><td style="padding:20px 0 0;">
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0">
<tr><td align="center" bgcolor="#F0FDFA" style="background:#F0FDFA;border:2px solid %s;border-radius:14px;padding:20px 8px;">
<div style="%s">%s</div>
</td></tr>
</table>
</td></tr>
%s
%s
<tr><td style="padding:20px 0 0;"><div style="border-top:1px solid #E2E8F0;font-size:0;line-height:0;">&nbsp;</div></td></tr>
%s
%s
</table>
</td></tr>
<tr><td style="%s">%s</td></tr>
</table>
</td></tr>
</table>
</body>
</html>`,
		lang,
		html.EscapeString(c.subject),
		reminderStyle("margin:0;padding:0;background:"+reminderPageBackground+";color:"+reminderBodyColor+";-webkit-text-size-adjust:100%;"),
		html.EscapeString(fmt.Sprintf(c.preheader, code)),
		reminderStyle("background:"+reminderPageBackground+";"),
		reminderStyle("padding:0 4px 12px;font-size:20px;font-weight:700;letter-spacing:0.02em;color:"+reminderButtonText+";"),
		reminderStyle("background:"+reminderCardBackground+";border:1px solid #CCFBF1;border-radius:18px;padding:28px 22px;"),
		reminderStyle("font-size:22px;line-height:1.35;font-weight:700;color:"+reminderTitleColor+";"),
		html.EscapeString(c.title),
		paragraph("16px", reminderBodyColor, "10px 0 0", c.intro),
		reminderButtonColor,
		codeStyle,
		html.EscapeString(code),
		paragraph("13px", reminderMutedColor, "10px 0 0", c.copyHint),
		paragraph("15px", reminderBodyColor, "14px 0 0", expiry),
		paragraph("13px", reminderMutedColor, "16px 0 0", c.ignore),
		paragraph("13px", reminderMutedColor, "8px 0 0", c.safety),
		reminderStyle("padding:16px 4px 0;font-size:12px;line-height:1.5;color:"+reminderMutedColor+";"),
		html.EscapeString(c.footer),
	)

	return Template{Subject: c.subject, Text: text, HTML: htmlBody}
}
