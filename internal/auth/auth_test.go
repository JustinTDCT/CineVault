package auth

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestHashVerify(t *testing.T) {
	h, err := Hash("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "pbkdf2-sha256$600000$") {
		t.Errorf("hash %q", h)
	}
	if !Verify(h, "correct horse battery") || Verify(h, "correct horse batterz") || Verify("", "x") || Verify("md5$1$a$b", "x") {
		t.Error("verify")
	}
	pin, _ := Hash("4821")
	if !Verify(pin, "4821") || Verify(pin, "4822") {
		t.Error("pin")
	}
}

func TestRules(t *testing.T) {
	if CheckPassword("short") == nil || CheckPassword("twelve chars") != nil {
		t.Error("password length")
	}
	for pin, ok := range map[string]bool{"1234": true, "12345678": true, "123": false, "123456789": false, "12a4": false, "": false} {
		if (CheckPIN(pin) == nil) != ok {
			t.Errorf("PIN %q", pin)
		}
	}
}

func TestTokens(t *testing.T) {
	a, sa, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := NewToken()
	if a == b || len(a) < 40 || !bytes.Equal(sa, TokenSum(a)) || bytes.Equal(sa, TokenSum(b)) {
		t.Error("tokens")
	}
}

func TestSetupCode(t *testing.T) {
	c, err := NewSetupCode()
	if err != nil || len(c) != 9 || c[4] != '-' || strings.ContainsAny(c, "01OIL") {
		t.Fatalf("code %q %v", c, err)
	}
	if !SameCode(strings.ToLower(strings.ReplaceAll(c, "-", " ")), c) || SameCode("", c) || SameCode(c, "") || SameCode("AAAA-AAAA", c) {
		t.Error("compare")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	l := &Limiter{Max: 3, Lock: 5 * time.Minute, Now: func() time.Time { return now }}
	if l.Fail("k") || l.Fail("k") {
		t.Fatal("locked too soon")
	}
	if !l.Fail("k") {
		t.Fatal("third failure should lock")
	}
	if locked, _ := l.Locked("k"); !locked {
		t.Error("not locked")
	}
	if locked, _ := l.Locked("other"); locked {
		t.Error("other key locked")
	}
	now = now.Add(6 * time.Minute)
	if locked, _ := l.Locked("k"); locked {
		t.Error("lock didn't end")
	}
	if l.Fail("k") {
		t.Error("count didn't restart after the lock")
	}
	l.Clear("k")
	l.Fail("k")
	if l.Fail("k") {
		t.Error("clear didn't forget")
	}
}
