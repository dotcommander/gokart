//go:build unix

package generator

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

func TestExecRunnerCancelsProcessGroup(t *testing.T) {
	const testArg = "-test.run=^TestExecRunnerCancelsProcessGroup$"
	if i := slices.Index(os.Args, "--"); i >= 0 && len(os.Args) == i+3 {
		mode, address := os.Args[i+1], os.Args[i+2]
		switch mode {
		case "parent":
			child := exec.Command(os.Args[0], testArg, "--", "child", address)
			child.Stdout = os.Stdout // inherit the runner's output pipe
			if err := child.Run(); err != nil {
				t.Fatal(err)
			}
			return
		case "child":
			conn, err := net.Dial("tcp", address)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = conn.Close() })
			<-time.After(15 * time.Second) // bound helper lifetime even on failure
			return
		}
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- (execRunner{}).Run(ctx, Command{Name: os.Args[0],
			Args: []string{testArg, "--", "parent", listener.Addr().String()}, Stdout: io.Discard})
	}()
	if err := listener.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	// Only the grandchild connects. It holds this independent connection until exit.
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled command succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runner did not return after cancellation")
	}
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("grandchild connection still open or failed: %v", err)
	}
}
