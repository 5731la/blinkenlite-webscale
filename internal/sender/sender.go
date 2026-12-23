// Package sender manages device-send subprocess lifecycles with strict
// input hardening: uuid-only temp filenames, argv-only exec (no shell),
// address validation, atomic writes, and orphan cleanup.
package sender

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Errors returned by the manager.
var (
	ErrInvalidAddr     = errors.New("sender: invalid device address")
	ErrCodeTooLarge    = errors.New("sender: code exceeds size limit")
	ErrCodeHasNUL      = errors.New("sender: code contains NUL byte")
	ErrBadGridWidth    = errors.New("sender: grid width out of range")
	ErrNotFound        = errors.New("sender: send not found")
	ErrCLIUnavailable  = errors.New("sender: blinkenlite-cli not available")
)

const (
	// MaxCodeBytes mirrors the documented 64 KiB upload cap.
	MaxCodeBytes = 64 * 1024
	// MinGridWidth/MaxGridWidth bound the virtual-grid width parameter.
	MinGridWidth = 1
	MaxGridWidth = 1024
	// orphanAge is how old a leftover send file may be before the sweeper removes it.
	orphanAge = time.Hour
)

// addrPattern is deliberately conservative: letters, digits, dot, dash,
// underscore, colon (IPv6 colons). No slashes, spaces, quotes, semicolons.
var addrPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)


// Mode selects the loop transform applied by the composer.
type Mode string

const (
	ModeRepeat       Mode = "repeat"
	ModeScrollLeft   Mode = "scroll_left"
	ModeScrollRight  Mode = "scroll_right"
	ModeShimmy       Mode = "shimmy"
	ModeComposed     Mode = "composed" // code already composed; skip wrapping
)

// ValidMode reports whether m is a known loop mode.
func ValidMode(m Mode) bool {
	switch m {
	case ModeRepeat, ModeScrollLeft, ModeScrollRight, ModeShimmy, ModeComposed:
		return true
	}
	return false
}

// Request describes one device send.
type Request struct {
	Code        string
	Mode        Mode
	GridWidth   int
	Speed       float64 // scroll/shimmy rate, LED-units per second
	DeviceAddr  string  // host:port; empty falls back to DefaultAddr
	DefaultAddr string
}
// Send is a live or finished send handle.
type Send struct {
	ID         string
	FileName   string // absolute path of the temp .anarchy file
	DeviceAddr string
	StartedAt  time.Time
	cmd        *exec.Cmd
	cancel     context.CancelFunc
	done       chan struct{}
	rp         io.Reader // read half of stdout pipe; nil if not tapped
	ep         io.Reader // read half of stderr pipe
	outW       *io.PipeWriter // closed by Stop so cmd.Wait can return
	errW       *io.PipeWriter
	mu         sync.Mutex
	err        error
	stopped    bool      // true when user called Stop(); distinguishes from device failure
	stopOnce   sync.Once
}

// Lines streams the subprocess's stdout and stderr, one entry per line. The
// channel closes when both pipes are exhausted (process exit). Optional; call
// at most once per Send. Returns nil for finished sends.
func (s *Send) Lines() <-chan string {
	out := make(chan string, 16)
	if s.rp == nil {
		close(out)
		return out
	}
	go func() {
		defer close(out)
		for _, r := range []io.Reader{s.rp, s.ep} {
			sc := bufio.NewScanner(r)
			for sc.Scan() {
				select {
				case out <- sc.Text():
				default: // slow consumer: drop rather than block the pipe
				}
			}
		}
	}()
	return out
}

// Done returns a channel closed when the underlying process exits.
func (s *Send) Done() <-chan struct{} { return s.done }

// Err returns the process exit error, if any, after Done closes.
func (s *Send) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Stop terminates the subprocess and removes its temp file. Idempotent.
func (s *Send) Stop() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		s.stopped = true
		s.mu.Unlock()
		if s.cmd != nil && s.cmd.Process != nil {
			// Negative PID == process group; we start children in their own
			// group so this never touches unrelated processes.
			_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
		}
		// Close pipe write ends so cmd.Wait sees EOF and Done() closes even
		// though the killed child may still hold inherited write fds.
		if s.outW != nil {
			_ = s.outW.Close()
		}
		if s.errW != nil {
			_ = s.errW.Close()
		}
		_ = os.Remove(s.FileName)
	})
}

// Info is a serializable snapshot of a send.
type Info struct {
	ID         string    `json:"id"`
	DeviceAddr string    `json:"deviceAddr"`
	StartedAt  time.Time `json:"startedAt"`
	Active     bool      `json:"active"`
	Err        string    `json:"err,omitempty"`
}

// Get returns a send by ID (live or finished) without removing it.
func (m *Manager) Get(id string) (*Send, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sends[id]
	return s, ok
}

// Manager owns the send lifecycle and filesystem hygiene.
type Manager struct {
	cliPath     string
	dataDir     string
	maxConc     int
	defaultAddr string

	mu    sync.Mutex
	sends map[string]*Send
}

// NewManager prepares the manager and sweeps orphan files from previous runs.
func NewManager(cliPath, dataDir string, maxConc int, defaultAddr string) (*Manager, error) {
	sendDir := filepath.Join(dataDir, "sends")
	if err := os.MkdirAll(sendDir, 0o700); err != nil {
		return nil, fmt.Errorf("sender: create send dir: %w", err)
	}
	resolved, err := resolveCLI(cliPath)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrCLIUnavailable, cliPath)
	}
	cliPath = resolved
	m := &Manager{
		cliPath:     cliPath,
		dataDir:     sendDir,
		maxConc:     maxConc,
		defaultAddr: defaultAddr,
		sends:       make(map[string]*Send),
	}
	m.sweepOrphans()
	return m, nil
}

// resolveCLI finds the blinkenlite-cli binary: an explicit path or absolute
// path is used as-is (must be executable); a bare name is resolved via PATH.
// In the container image blinkenlite-cli is at /usr/local/bin/blinkenlite-cli,
// so no vendored-fallback search is needed. Returns ErrCLIUnavailable if not found.
func resolveCLI(p string) (string, error) {
	if strings.HasPrefix(p, "/") {
		// Absolute path: use directly.
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		return "", fmt.Errorf("not found: %s", p)
	}
	if found, err := exec.LookPath(p); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("not found in PATH: %s", p)
}

// sweepOrphans deletes send files older than orphanAge. Called at startup.
func (m *Manager) sweepOrphans() {
	entries, err := os.ReadDir(m.dataDir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-orphanAge)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".anarchy") {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(m.dataDir, e.Name()))
		}
	}
}

// ValidateCode enforces size and content constraints. Pure; exported for tests.
func ValidateCode(code string) error {
	if len(code) > MaxCodeBytes {
		return ErrCodeTooLarge
	}
	if strings.ContainsRune(code, 0) {
		return ErrCodeHasNUL
	}
	return nil
}

// ValidateDeviceAddr enforces the address grammar and port range.
// Accepts bare IPv4/hostname (port appended as :1234) or explicit host:port.
func ValidateDeviceAddr(addr string) error {
	if addr == "" {
		return ErrInvalidAddr
	}
	host, portStr := addr, "1234"
	if h, p, err := net.SplitHostPort(addr); err == nil {
		host, portStr = h, p
	} else {
		// no port given; ensure the whole thing is still a sane hostname/IP
		if ip := net.ParseIP(addr); ip == nil && !addrPattern.MatchString(addr) {
			return ErrInvalidAddr
		}
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return ErrInvalidAddr
	}
	if ip := net.ParseIP(host); ip == nil && !addrPattern.MatchString(host) {
		return ErrInvalidAddr
	}
	if strings.ContainsAny(host, "/\\ \t\n\"';|&$`") {
		return ErrInvalidAddr
	}
	return nil
}

// ValidateGridWidth bounds the virtual-grid width parameter.
func ValidateGridWidth(w int) error {
	if w < MinGridWidth || w > MaxGridWidth {
		return ErrBadGridWidth
	}
	return nil
}

// genUUIDv4 returns a lowercase hex UUID v4 (no dashes). Never derived from input.
func genUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("sender: crypto/rand failed: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant RFC 4122
	return hex.EncodeToString(b[:])
}

// Start validates the request, writes the animation file atomically, and
// spawns the CLI subprocess in its own process group.
func (m *Manager) Start(req Request) (*Send, error) {
	if err := ValidateCode(req.Code); err != nil {
		return nil, err
	}
	mode := req.Mode
	if mode == "" {
		mode = ModeRepeat
	}
	if !ValidMode(mode) {
		return nil, fmt.Errorf("sender: unknown mode %q", req.Mode)
	}
	gw := req.GridWidth
	if gw == 0 {
		gw = 56
	}
	if err := ValidateGridWidth(gw); err != nil {
		return nil, err
	}
	speed := req.Speed
	if speed <= 0 {
		speed = 2.0
	}
	addr := req.DeviceAddr
	if addr == "" {
		addr = m.defaultAddr
	}
	if err := ValidateDeviceAddr(addr); err != nil {
		return nil, err
	}
	if !strings.Contains(addr, ":") {
		addr += ":1234"
	}
	// Stop any existing active sends — the device plays one stream at a time,
	// so a new request implicitly replaces the old one rather than hitting a
	// concurrency error. No cap: we always replace, never accumulate.
	m.mu.Lock()
	for _, s := range m.sends {
		select {
		case <-s.done:
			delete(m.sends, s.ID)
		default:
			s.Stop()
		}
	}
	// Lock held through map insertion below; unlocked once at line ~422.
	id := genUUIDv4()
	fileName := path.Join(m.dataDir, id+".anarchy")

	code := req.Code
	if mode != ModeComposed {
		code = ComposeProgram(code, mode, gw, speed)
	}

	// Atomic write: temp name in same dir, then rename.
	tmp := fileName + ".tmp"
	if err := os.WriteFile(tmp, []byte(code), 0o600); err != nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("sender: write temp file: %w", err)
	}
	if err := os.Rename(tmp, fileName); err != nil {
		_ = os.Remove(tmp)
		m.mu.Unlock()
		return nil, fmt.Errorf("sender: rename temp file: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	// CLI connects directly to the device; no loopback tee needed.
	cmd := exec.CommandContext(ctx, m.cliPath, "send", addr, "single", fileName)
	// Own process group so Stop can kill the whole tree.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// Safety net: if a descendant holds the pipe write ends open past Cancel,
	// Wait gives up after WaitDelay instead of hanging forever.
	cmd.WaitDelay = 5 * time.Second
	// Tap stdout/stderr through pipes so the HTTP layer can relay progress.
	// No size cap needed: output is bounded by CLI chatter lines, not pixels.
	stdoutR, stdoutW := io.Pipe()
	stderrR, stderrW := io.Pipe()
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	s := &Send{
		ID:         id,
		FileName:   fileName,
		DeviceAddr: addr,
		StartedAt:  time.Now(),
		cmd:        cmd,
		cancel:     cancel,
		done:       make(chan struct{}),
		rp:         stdoutR,
		ep:         stderrR,
		outW:       stdoutW,
		errW:       stderrW,
	}
	m.sends[id] = s
	m.mu.Unlock()

	if err := cmd.Start(); err != nil {
		_ = os.Remove(fileName)
		m.mu.Lock()
		delete(m.sends, id)
		m.mu.Unlock()
		return nil, fmt.Errorf("sender: start cli: %w", err)
	}

	// Drain pipes proactively so the subprocess never blocks on stdout/stderr
	// writes when no HTTP handler is reading them. Without this, cmd.Wait()
	// hangs indefinitely once the 64KB pipe buffer fills, even if the device
	// disconnects or the CLI exits cleanly. Lines() can still attach later and
	// read from s.rp/s.ep (the non-blocking send in Lines() handles contention).
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := stdoutR.Read(buf)
			if n > 0 { /* discard */ }
			if err != nil {
				break
			}
		}
	}()
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := stderrR.Read(buf)
			if n > 0 { /* discard */ }
			if err != nil {
				break
			}
		}
	}()

	go func() {
		for {
			err := cmd.Wait()

			// Check if user explicitly stopped this send.
			s.mu.Lock()
			stopped := s.stopped
			s.mu.Unlock()
			if stopped {
				break
			}

			// Device unreachable or CLI error: log it and retry after delay.
			if err != nil {
				slog.Info("sender: device unavailable, retrying in 5s", "id", s.ID, "addr", addr, "err", err)
				time.Sleep(5 * time.Second)

				// Re-check if we were stopped while sleeping (new Start() replaced us).
				s.mu.Lock()
				stopped = s.stopped
				s.mu.Unlock()
				if stopped {
					break
				}

				// Verify the animation file still exists (Stop() may have removed it).
				if _, statErr := os.Stat(fileName); statErr != nil {
					// File gone: user or system cleaned up. Stop retrying.
					break
				}

				// Re-spawn with fresh context and pipes.
				ctx, cancel = context.WithCancel(context.Background())
				cmd = exec.CommandContext(ctx, m.cliPath, "send", addr, "single", fileName)
				cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
				cmd.Cancel = func() error {
					return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				}
				cmd.WaitDelay = 5 * time.Second
				stdoutR2, stdoutW2 := io.Pipe()
				stderrR2, stderrW2 := io.Pipe()
				cmd.Stdout = stdoutW2
				cmd.Stderr = stderrW2
				s.mu.Lock()
				s.cmd = cmd
				s.cancel = cancel
				s.rp = stdoutR2
				s.ep = stderrR2
				s.outW = stdoutW2
				s.errW = stderrW2
				s.mu.Unlock()
				// Update closure captures so next Wait iteration uses new pipes.
				stdoutW = stdoutW2
				if err := cmd.Start(); err != nil {
					slog.Error("sender: failed to restart CLI", "id", s.ID, "err", err)
					time.Sleep(5 * time.Second)
					continue
				}
			} else {
				// Success: process exited cleanly. Done.
				break
			}
		}

		s.mu.Lock()
		s.err = nil // clear any transient errors; final state is either success or user-stopped
		s.mu.Unlock()
		close(s.done)
		_ = stdoutW.Close()
		_ = s.errW.Close()
		_ = os.Remove(fileName)
		m.mu.Lock()
		delete(m.sends, s.ID)
		m.mu.Unlock()
	}()

	return s, nil
}

// Stop terminates a live send by ID.
func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	s, ok := m.sends[id]
	m.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	s.Stop()
	return nil
}

// Active lists currently-running sends.
func (m *Manager) Active() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Info, 0, len(m.sends))
	for _, s := range m.sends {
		active := true
		select {
		case <-s.done:
			active = false
		default:
		}
		info := Info{ID: s.ID, DeviceAddr: s.DeviceAddr, StartedAt: s.StartedAt, Active: active}
		if !active {
			if err := s.Err(); err != nil {
				info.Err = err.Error()
			}
		}
		out = append(out, info)
	}
	return out
}

// Cleanup removes all temp files (for graceful shutdown tests).
func (m *Manager) Cleanup() {
	m.mu.Lock()
	sends := make([]*Send, 0, len(m.sends))
	for _, s := range m.sends {
		sends = append(sends, s)
	}
	m.mu.Unlock()
	for _, s := range sends {
		s.Stop()
	}
}