package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// built makes the program look as if it had been built with the given
// -ldflags version ("" for none) and with the given record from the toolchain
// (nil for none).
func built(t *testing.T, set string, record *debug.BuildInfo) {
	t.Helper()
	oldVersion, oldRead := version, readBuildInfo
	version = set
	readBuildInfo = func() (*debug.BuildInfo, bool) { return record, record != nil }
	t.Cleanup(func() { version, readBuildInfo = oldVersion, oldRead })
}

// A program installed with "go install ...@<version>" is not built with
// -ldflags: the only version it carries is the one the toolchain recorded.
func TestVersionReportsWhatTheToolchainRecorded(t *testing.T) {
	stamped := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	const fromACheckout = "v2.0.0-alpha.1.0.20261215180000-0123456789ab+dirty"
	tests := []struct {
		name   string
		set    string
		record *debug.BuildInfo
		want   string
	}{
		{"an installed release reports its tag", "", stamped("v2.0.0-alpha.1"), "mneme v2.0.0-alpha.1\n"},
		{"a build from a checkout reports the version of its commit", "", stamped(fromACheckout), "mneme " + fromACheckout + "\n"},
		{"a version set at build time wins", "1.2.3", stamped("v2.0.0-alpha.1"), "mneme 1.2.3\n"},
		{"a build the toolchain did not stamp reports dev", "", stamped("(devel)"), "mneme dev\n"},
		{"an empty record reports dev", "", stamped(""), "mneme dev\n"},
		{"no record reports dev", "", nil, "mneme dev\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			built(t, tt.set, tt.record)
			code, stdout, stderr := newHarness(t).run("version")
			if code != 0 || stdout != tt.want || stderr != "" {
				t.Errorf("mneme version: exit %d, stdout %q, stderr %q; want exit 0, stdout %q and nothing on stderr",
					code, stdout, stderr, tt.want)
			}
		})
	}
}

// Every interface shows one version. The test binary carries no record from
// the toolchain, so the command line and the MCP server both say "dev".
func TestTheMCPServerAnnouncesTheVersionTheCommandLinePrints(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a process")
	}
	h := newHarness(t)
	printed := strings.TrimPrefix(strings.TrimSpace(h.mustRun("version")), "mneme ")

	cmd := exec.Command(os.Args[0], "mcp")
	cmd.Env = append(os.Environ(), asBinary+"=1",
		envDataDir+"="+h.env[envDataDir], envEngramBin+"="+h.env[envEngramBin],
		envJournalDir+"="+filepath.Join(h.env[envDataDir], "no-journal"))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Closing its input ends the server, whatever the test finds.
	t.Cleanup(func() {
		stdin.Close()
		_ = cmd.Wait()
	})

	const hello = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":` +
		`{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}`
	if _, err := stdin.Write([]byte(hello + "\n")); err != nil {
		t.Fatal(err)
	}
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		answer <- line
	}()
	var line string
	select {
	case line = <-answer:
	case <-time.After(30 * time.Second):
		t.Fatalf("the MCP server did not answer; stderr: %s", stderr.String())
	}

	var reply struct {
		Result struct {
			ServerInfo struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(line), &reply); err != nil {
		t.Fatalf("the MCP server answered %q: %v", line, err)
	}
	if got := reply.Result.ServerInfo; got.Name != "mneme" || got.Version != printed {
		t.Errorf("the MCP server announces %s %q; the command line prints %q", got.Name, got.Version, printed)
	}
}
