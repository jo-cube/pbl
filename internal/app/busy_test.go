package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/jo-cube/pbl/internal/store"
)

func TestCLIBusyDatabase(t *testing.T) {
	if os.Getenv("PBL_LOCK_HELPER") == "1" {
		s, err := store.Open("db")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Init(); err != nil {
			_ = s.Close()
			t.Fatal(err)
		}
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCLIBusyDatabase$")
	cmd.Env = append(os.Environ(), "PBL_LOCK_HELPER=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("lock holder: %v: %s", err, &stderr)
		}
	})
	if ready, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || ready != "ready\n" {
		t.Fatalf("lock holder ready=%q err=%v", ready, err)
	}
	want := "pbl: database \"db\" is busy: another pbl process has it open; stage same-database pipeline steps through a file\n"
	for _, command := range []string{"init", "info"} {
		out, stderr, code := run(t, "db", "", command)
		if out != "" || stderr != want || code != 5 {
			t.Errorf("%s out=%q stderr=%q code=%d", command, out, stderr, code)
		}
	}
	out, readStderr, code := run(t, "db", "", "get", "users", "u1")
	if out != "" || readStderr != want || code != 5 {
		t.Errorf("get out=%q stderr=%q code=%d", out, readStderr, code)
	}
	c := &cli{dbPath: "db"}
	for _, open := range []func() (*store.Store, error){c.openExisting, c.openReadOnly} {
		_, err = open()
		var errno syscall.Errno
		if !errors.As(err, &errno) || !(errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES)) {
			t.Fatalf("lock cause lost: %v", err)
		}
	}
}
