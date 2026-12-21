// Unit tests for the sender package: validation, UUID filenames, concurrency cap,
// temp-file hygiene. Pure-Go; no subprocess or filesystem side effects beyond
// the manager's own data dir (which we point at t.TempDir()).
package sender

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidateCode_RejectsTooLarge(t *testing.T) {
	big := strings.Repeat("a", MaxCodeBytes+1)
	if err := ValidateCode(big); err != ErrCodeTooLarge {
		t.Errorf("expected ErrCodeTooLarge, got %v", err)
	}
}

func TestValidateCode_RejectsNUL(t *testing.T) {
	if err := ValidateCode("r=1;\x00g=2;"); err != ErrCodeHasNUL {
		t.Errorf("expected ErrCodeHasNUL, got %v", err)
	}
}

func TestValidateCode_AcceptsNormal(t *testing.T) {
	if err := ValidateCode("r=x;g=y;b=time;"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateDeviceAddr(t *testing.T) {
	cases := []struct {
		addr string
		ok   bool
	}{
		{"192.168.100.176:1234", true},
		{"localhost:8080", true},
		{"my-device.local:1234", true},
		{"[::1]:1234", true},
		{"::1", true}, // bare IPv6 gets default port
		{"192.168.1.1", true},
		{"", false},
		{"host:0", false},
		{"host:99999", false},
		{"host:notaport", false},
		{"; rm -rf /", false},
		{"$(whoami)", false},
		{"a|b", false},
		{"a&&b", false},
		{"../../etc/passwd", false}, // slashes rejected by pattern
		{"a b", false},
		{"a\tb", false},
		{"a\nb", false},
	}
	for _, c := range cases {
		err := ValidateDeviceAddr(c.addr)
		if (err == nil) != c.ok {
			t.Errorf("addr %q: ok=%v but err=%v", c.addr, c.ok, err)
		}
	}
}

func TestValidateGridWidth(t *testing.T) {
	if err := ValidateGridWidth(56); err != nil {
		t.Errorf("56 should be valid: %v", err)
	}
	if err := ValidateGridWidth(0); err != ErrBadGridWidth {
		t.Errorf("0 should be invalid")
	}
	if err := ValidateGridWidth(1025); err != ErrBadGridWidth {
		t.Errorf("1025 should be invalid")
	}
}

func TestGenUUIDv4_FormatAndUniqueness(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 1000; i++ {
		u := genUUIDv4()
		if len(u) != 32 {
			t.Fatalf("uuid length %d != 32", len(u))
		}
		for _, ch := range u {
			if !strings.ContainsRune("0123456789abcdef", ch) {
				t.Fatalf("non-hex char %q in %q", ch, u)
			}
		}
		if seen[u] {
			t.Fatalf("duplicate uuid generated: %s", u)
		}
		seen[u] = true
	}
}

func TestManager_StartCreatesFileAndCleansUp(t *testing.T) {
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	// Fake CLI that just sleeps briefly then exits 0.
	fakeCLI := filepath.Join(tmp, "fake-cli.sh")
	script := "#!/bin/sh\nsleep 0.05\nexit 0\n"
	if err := os.WriteFile(fakeCLI, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(fakeCLI, dataDir, 1, "127.0.0.1:1234")
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	s, err := m.Start(Request{Code: "r=x;", Mode: ModeRepeat, GridWidth: 56})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	// File must exist immediately after Start with uuid name in sends/
	if _, err := os.Stat(s.FileName); err != nil {
		t.Errorf("temp file missing after start: %v", err)
	}
	if !strings.HasPrefix(filepath.Base(s.FileName), s.ID) {
		t.Errorf("filename %q does not start with send id %q", filepath.Base(s.FileName), s.ID)
	}
	<-s.Done()
	// After completion the file is removed asynchronously; give it a moment.
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(s.FileName); os.IsNotExist(err) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(s.FileName); !os.IsNotExist(err) {
		t.Errorf("temp file not cleaned up after done: %v", err)
	}
}

func TestManager_ConcurrencyAutoReplace(t *testing.T) {
	tmp := t.TempDir()
	fakeCLI := filepath.Join(tmp, "slow.sh")
	_ = os.WriteFile(fakeCLI, []byte("#!/bin/sh\nsleep 5\n"), 0o755)
	m, _ := NewManager(fakeCLI, tmp, 1, "127.0.0.1:1234")
	s1, err := m.Start(Request{Code: "r=1;", Mode: ModeRepeat})
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	// Second start should auto-stop the first and succeed.
	s2, err := m.Start(Request{Code: "r=2;", Mode: ModeRepeat})
	if err != nil {
		t.Fatalf("second start (should auto-replace): %v", err)
	}
	// Wait for first to finish (it was stopped).
	<-s1.Done()
	m.Cleanup()
	_ = s2
}

func TestSweepOrphansRemovesOldFiles(t *testing.T) {
	tmp := t.TempDir()
	sendDir := filepath.Join(tmp, "sends")
	_ = os.MkdirAll(sendDir, 0o700)
	old := filepath.Join(sendDir, "oldfile.anarchy")
	_ = os.WriteFile(old, []byte("r=1;"), 0o600)
	// backdate mtime by 2 hours
	future := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(old, future, future)
	_, _ = NewManager("/bin/true", tmp, 1, "")
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("orphan file not swept: %v", err)
	}
}