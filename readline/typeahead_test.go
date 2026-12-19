//go:build darwin || linux

package readline

import (
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/term"
)

func ioctl(f *os.File, req uintptr, arg unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

// onPty points stdin and stdout at a new pseudo-terminal and returns the
// user's end of it, and a function giving what has been written to the screen.
func onPty(t *testing.T) (user *os.File, screen func() string) {
	t.Helper()
	user, tty, err := openPty()
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	size := [4]uint16{24, 80}
	if err := ioctl(tty, syscall.TIOCSWINSZ, unsafe.Pointer(&size)); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var out strings.Builder
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := user.Read(buf)
			mu.Lock()
			out.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = tty, tty
	t.Cleanup(func() {
		os.Stdin, os.Stdout = stdin, stdout
		tty.Close()
		user.Close()
	})
	return user, func() string {
		mu.Lock()
		defer mu.Unlock()
		return out.String()
	}
}

// readLine is ReadLine, failing the test if it is still waiting for input.
func readLine(t *testing.T, r *Readline) string {
	t.Helper()
	type result struct {
		line string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := r.ReadLine()
		done <- result{line, err}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got.line
	case <-time.After(5 * time.Second):
		t.Fatal("ReadLine is still waiting: typed input was lost")
		return ""
	}
}

// typeAtPrompt types keys once the next ReadLine is up. Sent any earlier, the
// terminal is in line mode and acts on keys like backspace and Ctrl-R itself.
func typeAtPrompt(user *os.File, screen func() string, keys string) {
	before := strings.Count(screen(), bracketedPasteOn)
	go func() {
		for range 5000 {
			if strings.Count(screen(), bracketedPasteOn) > before {
				io.WriteString(user, keys)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
}

// Whatever is typed before the prompt is up — as the shell starts, or while a
// command runs — belongs to the line, Enter included. The terminal here never
// sends anything by itself, so any byte that goes missing is the user's.
func TestTypedAheadInputIsKept(t *testing.T) {
	user, screen := onPty(t)
	const long = "echo abcdefghijklmnopqrstuvwxyz0123456789"
	if _, err := io.WriteString(user, "ls\r"+long+"\r\x1b[200~pasted text\x1b[201~\r"); err != nil {
		t.Fatal(err)
	}
	r := newTestReadline()
	r.SetPrompt("> ")
	for _, want := range []string{"ls", long, "pasted text"} {
		if got := readLine(t, r); got != want {
			t.Errorf("ReadLine = %q, want %q", got, want)
		}
	}
	if strings.Contains(screen(), "\x1b[6n") {
		t.Error("asked for the cursor position: the reply arrives mixed into typed input")
	}
}

// ReadLine takes its own line and no more: the rest is for the command it runs.
func TestReadLineLeavesTheNextLineToTheCommand(t *testing.T) {
	user, _ := onPty(t)
	if _, err := io.WriteString(user, "head -n 1\rfor the command\r"); err != nil {
		t.Fatal(err)
	}
	r := newTestReadline()
	if got := readLine(t, r); got != "head -n 1" {
		t.Fatalf("ReadLine = %q", got)
	}
	// Still in the terminal's queue, then, and looked at there.
	if _, err := term.MakeRaw(int(os.Stdin.Fd())); err != nil {
		t.Fatal(err)
	}
	left := make(chan string, 1)
	go func() {
		got := make([]byte, len("for the command\n"))
		n, _ := io.ReadFull(os.Stdin, got)
		left <- string(got[:n])
	}()
	select {
	case got := <-left:
		if got != "for the command\n" {
			t.Errorf("left for the command: %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the line for the command is gone")
	}
}

// Characters outside ASCII are typed a byte at a time, and are no less part of
// the line than pasted ones.
func TestTypedUnicodeIsKept(t *testing.T) {
	user, screen := onPty(t)
	for _, tc := range []struct{ name, keys, want string }{
		{"two to four bytes", "echo é日本🙂 x\r", "echo é日本🙂 x"},
		{"combining accent", "e\u0301\r", "e\u0301"},
		{"backspace takes one character", "añ日\x7f\x7fb\r", "ab"},
		{"inserted before another", "日b\x1b[D\x1b[Dé\r", "é日b"},
		{"cut short, the next key counts", "a\xc3b\xe6\x97\x7fc\r", "ac"},
		{"not UTF-8", "a\xff\xa9b\r", "ab"},
		{"control character", "a\u0085b\r", "ab"},
		{"search", "\x12日本\r", "echo é日本🙂 x"},
	} {
		r := newTestReadline()
		r.history = []string{"echo é日本🙂 x", "ls"}
		typeAtPrompt(user, screen, tc.keys)
		if got := readLine(t, r); got != tc.want {
			t.Errorf("%s: ReadLine = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Enter typed ahead arrives as a newline, in a search as at the prompt.
func TestNewlineSubmitsASearch(t *testing.T) {
	user, screen := onPty(t)
	r := newTestReadline()
	r.history = []string{"echo needle", "ls"}
	typeAtPrompt(user, screen, "\x12need\n")
	if got := readLine(t, r); got != "echo needle" {
		t.Errorf("ReadLine = %q", got)
	}
}
