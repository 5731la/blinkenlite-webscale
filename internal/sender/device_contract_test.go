// Fake-device contract test (PLAN §8 phase 6 acceptance): a local TCP listener
// impersonates the device; the real blinkenlite-cli subprocess is driven through
// sender.Manager and must stream 3096-byte RGB frames, each acknowledged with
// one byte. Stop must kill the stream cleanly. Skipped unless BLINKENLITE_CLI
// points at a runnable binary (default: the prebuilt release path).
package sender

import (
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

const (
	frameLen    = 3096 // 1032 pixels × RGB
	testTimeout = 10 * time.Second
)

func cliPathForTest(t *testing.T) string {
	t.Helper()
	p := os.Getenv("BLINKENLITE_CLI")
	if p == "" {
		p = "/home/gido5731/blinkenlite/target/release/blinkenlite-cli"
	}
	if _, err := exec.LookPath(p); err != nil {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("no blinkenlite-cli binary (%s); set BLINKENLITE_CLI to run contract tests", p)
		}
	}
	return p
}

// TestFakeDeviceContract streams composed code against a fake device and asserts
// frame shape + ACK protocol; then verifies Stop kills the stream cleanly.
func TestFakeDeviceContract(t *testing.T) {
	cli := cliPathForTest(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	type frame struct{ n int }
	gotFrames := make(chan frame, 1024)
	listenerDone := make(chan struct{})
	go func() {
		defer close(listenerDone)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, frameLen)
		for {
			n, err := readFull(conn, buf)
			if err != nil || n != frameLen {
				return
			}
			select {
			case gotFrames <- frame{n}:
			default:
			}
			if _, err := conn.Write([]byte{0}); err != nil { // ACK
				return
			}
		}
	}()

	tmp := t.TempDir()
	mgr, err := NewManager(cli, tmp, 1, ln.Addr().String())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Cleanup()

	s, err := mgr.Start(Request{Code: "r=x;g=y;b=time;", Mode: ModeRepeat, GridWidth: 56})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	deadline := time.After(testTimeout)
	frames := 0
collect:
	for {
		select {
		case f := <-gotFrames:
			frames++
			if f.n != frameLen {
				t.Errorf("frame length %d != %d", f.n, frameLen)
				break collect
			}
			if frames >= 5 {
				break collect
			}
		case <-deadline:
			break collect
		}
	}
	if frames < 3 {
		t.Fatalf("expected >=3 streamed frames within %v, got %d", testTimeout, frames)
	}

	// Stop must terminate the stream; process exit observable via Done().
	if err := mgr.Stop(s.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	select {
	case <-s.Done():
	case <-time.After(testTimeout):
		t.Fatal("send did not complete after Stop")
	}
	// After stop no further frames may arrive.
	select {
	case f := <-gotFrames:
		t.Errorf("frame arrived after Stop: %d bytes", f.n)
	case <-time.After(200 * time.Millisecond):
	}
	// Temp file cleaned up.
	if _, err := os.Stat(s.FileName); !os.IsNotExist(err) {
		t.Errorf("temp file %q still present after stop", s.FileName)
	}
	mgr.Cleanup()
	<-listenerDone
}

func readFull(c net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := c.Read(buf[total:])
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

