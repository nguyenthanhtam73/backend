package email

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/testaccount"
)

func TestSkipAutomatedTestRecipient(t *testing.T) {
	t.Parallel()
	for _, addr := range []string{
		"e2e@e2e.dadiary.test",
		"x@dadiary.test",
		"QA@Example.COM",
		"a@mail.example.org",
	} {
		if !testaccount.IsTestDomain(addr) {
			t.Fatalf("IsTestDomain(%q) expected true", addr)
		}
	}
	if testaccount.IsTestDomain("real@customer.co") {
		t.Fatal("customer domain should not be test")
	}

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	if SkipAutomatedTestRecipient("checkin_d0", "e2e@e2e.dadiary.test") != true {
		t.Fatal("expected skip")
	}
	line := logs.String()
	if !strings.Contains(line, "skipped test domain") || !strings.Contains(line, "checkin_d0") {
		t.Fatalf("log: %q", line)
	}
	if strings.Contains(line, "e2e@") {
		t.Fatalf("log must not contain address: %q", line)
	}
	if SkipAutomatedTestRecipient("checkin_d0", "real@customer.co") {
		t.Fatal("expected send")
	}
}
