package auth

import "testing"

func TestEmailCodeLimitShares(t *testing.T) {
	got := emailCodeLimits(DefaultEmailCodeDailyCap)
	if got.DailySends != 20 || got.LoginSends != 8 || got.IPSends != 5 || got.NewPoolSends != 5 || got.NewAccountSends != 2 {
		t.Fatalf("default limits %+v", got)
	}
	// A zero share would index past an empty window.
	for dailyCap := 1; dailyCap <= 200; dailyCap++ {
		l := emailCodeLimits(dailyCap)
		if min(l.LoginSends, l.IPSends, l.NewPoolSends, l.NewAccountSends) < 1 || l.LoginSends > dailyCap {
			t.Fatalf("cap %d: %+v", dailyCap, l)
		}
		if dailyCap > 1 && dailyCap-l.LoginSends < dailyCap/2 {
			t.Fatalf("cap %d leaves reset %d", dailyCap, dailyCap-l.LoginSends)
		}
	}
}
