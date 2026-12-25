package logging

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeQuery(t *testing.T) {
	if got := SanitizeQuery(""); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}

	raw := "q=hello&token=secret123&size=320&Password=pw1&apiKey=k1&api_key=k2&authorization=Bearer+x&secret=s1&key=k3&p=abc&t=def&s=ghi&oldpassword=old&newpassword=new"
	got := SanitizeQuery(raw)
	for _, leaked := range []string{"secret123", "pw1", "k1", "k2", "Bearer", "s1", "k3", "abc", "def", "ghi", "=old", "=new"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("expected secret %q to be masked in %q", leaked, got)
		}
	}
	for _, want := range []string{"q=hello", "size=320", "token=***", "Password=***", "apiKey=***", "api_key=***", "authorization=***", "secret=***", "key=***"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in sanitized query %q", want, got)
		}
	}

	if bad := SanitizeQuery("%zz"); bad != "<unparseable-query>" {
		t.Fatalf("expected <unparseable-query>, got %q", bad)
	}
}

func TestRotatingFileWriterWithBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storyhub.log")

	w, err := NewRotatingFileWriter(path, 20, 2)
	if err != nil {
		t.Fatalf("NewRotatingFileWriter: %v", err)
	}
	defer func() { _ = w.Close() }()

	chunks := []string{
		"111111111111\n", // 13 bytes
		"222222222222\n", // triggers rotate -> .1 has 1s
		"333333333333\n", // triggers rotate -> .2 has 1s, .1 has 2s
		"444444444444\n", // triggers rotate -> .2 has 2s, .1 has 3s, main has 4s
	}
	for _, c := range chunks {
		if _, err := w.Write([]byte(c)); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}

	checkContent := func(p, want string) {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", p, err)
		}
		if string(b) != want {
			t.Fatalf("file %s content mismatch: got %q want %q", p, string(b), want)
		}
	}

	checkContent(path, "444444444444\n")
	checkContent(path+".1", "333333333333\n")
	checkContent(path+".2", "222222222222\n")
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("expected no .3 backup, err=%v", err)
	}
}

func TestRotatingFileWriterNoBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storyhub.log")

	w, err := NewRotatingFileWriter(path, 15, 0)
	if err != nil {
		t.Fatalf("NewRotatingFileWriter: %v", err)
	}
	defer func() { _ = w.Close() }()

	if _, err := w.Write([]byte("aaaaaaaaaa\n")); err != nil {
		t.Fatalf("Write 1: %v", err)
	}
	if _, err := w.Write([]byte("bbbbbbbbbb\n")); err != nil {
		t.Fatalf("Write 2: %v", err)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(b) != "bbbbbbbbbb\n" {
		t.Fatalf("expected overwritten log file with latest content, got %q", string(b))
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatalf("expected no .1 backup when maxBackups=0, err=%v", err)
	}
}

func TestSetupAndDebugAndFallback(t *testing.T) {
	origOut := log.Writer()
	origFlags := log.Flags()
	defer func() {
		log.SetOutput(origOut)
		log.SetFlags(origFlags)
		debugEnabled.Store(false)
	}()

	// Valid log file + debug level
	dir := t.TempDir()
	logPath := filepath.Join(dir, "sub", "app.log")
	h, err := Setup(Options{FilePath: logPath, MaxSizeMB: 1, MaxBackups: 1, Level: "DEBUG"})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if !IsDebug() {
		t.Fatalf("expected debug enabled")
	}
	if h.FilePath() != filepath.Clean(logPath) {
		t.Fatalf("unexpected FilePath: %q", h.FilePath())
	}
	log.Println("hello rotated log")
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(data), "hello rotated log") {
		t.Fatalf("expected log line in file, err=%v data=%q", err, string(data))
	}

	// Fallback when path is a directory (cannot open as file)
	h2, err := Setup(Options{FilePath: dir, Level: "info"})
	if err != nil {
		t.Fatalf("Setup fallback should not return error, got %v", err)
	}
	if IsDebug() {
		t.Fatalf("expected debug disabled for info level")
	}
	if h2.FilePath() != "" {
		t.Fatalf("expected empty FilePath on fallback, got %q", h2.FilePath())
	}
	_ = h2.Close()

	// Disable file logging
	h3, err := Setup(Options{FilePath: "", Level: "info"})
	if err != nil || h3.FilePath() != "" {
		t.Fatalf("expected stderr-only handle, h3=%v err=%v", h3, err)
	}
}

func TestDumpGoroutines(t *testing.T) {
	origOut := log.Writer()
	defer log.SetOutput(origOut)

	var buf bytes.Buffer
	log.SetOutput(&buf)
	DumpGoroutines("unit-test")

	out := buf.String()
	if !strings.Contains(out, "GOROUTINE DUMP BEGIN (reason=unit-test") {
		t.Fatalf("missing dump begin header in %q", out)
	}
	if !strings.Contains(out, "GOROUTINE DUMP END (reason=unit-test)") {
		t.Fatalf("missing dump end footer in %q", out)
	}
}
