package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// program is the compiled bridge: these tests use it as people do.
var program string

func TestMain(m *testing.M) {
	folder, err := os.MkdirTemp("", "bridge-test-")
	if err != nil {
		panic(err)
	}
	program = filepath.Join(folder, "agent-bridge")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		panic(string(output))
	}
	code := m.Run()
	os.RemoveAll(folder)
	os.Exit(code)
}

// library is an imaginary server, to prove that nothing about it is written in
// the bridge.
type library struct {
	*httptest.Server
	expired atomic.Bool
	// Live streams that are open, and what to send through them.
	streams atomic.Int32
	notices chan string
	strange atomic.Int32
	waits   atomic.Int32
}

func openLibrary(t *testing.T) *library {
	l := &library{notices: make(chan string)}
	send := func(w http.ResponseWriter, status int, body string) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
	routes := http.NewServeMux()
	routes.HandleFunc("GET /lib/manifest", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, `{"success":true,"data":{"name":"Library","instructions":"Lend <books>.","tools":[
			{"name":"find_book","description":"Finds a book","inputSchema":{"type":"object"},"readOnly":true},
			{"name":"lend","description":"Lends it","inputSchema":{"type":"object"}},
			{"name":"wait","description":"Waits","inputSchema":{"type":"object"},"readOnly":true}]},"error":null}`)
	})
	routes.HandleFunc("POST /lib/tools/find_book", func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Title string }
		json.NewDecoder(r.Body).Decode(&input)
		if input.Title == "" {
			send(w, 400, `{"success":false,"data":null,"error":{"code":"NO_TITLE","message":"Say which one"}}`)
			return
		}
		send(w, 200, fmt.Sprintf(`{"success":true,"data":{"found":%q},"error":null}`, input.Title))
	})
	routes.HandleFunc("POST /lib/tools/lend", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/lib/manifest", http.StatusFound)
	})
	routes.HandleFunc("POST /lib/tools/wait", func(w http.ResponseWriter, r *http.Request) {
		turn := l.waits.Add(1)
		send(w, 200, fmt.Sprintf(`{"success":true,"data":{"again":%t,"waits":%d},"error":null}`, turn < 3, turn))
	})
	routes.HandleFunc("GET /lib/events", func(w http.ResponseWriter, r *http.Request) {
		l.streams.Add(1)
		defer l.streams.Add(-1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: ready\ndata: {}\n\n")
		for {
			w.(http.Flusher).Flush()
			select {
			case notice := <-l.notices:
				io.WriteString(w, notice)
			case <-r.Context().Done():
				return
			}
		}
	})
	l.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			l.strange.Add(1)
		}
		if l.expired.Load() {
			send(w, 401, `{"success":false,"data":null,"error":{"code":"EXPIRED","message":"Ask for another token"}}`)
			return
		}
		routes.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		l.CloseClientConnections()
		l.Close()
	})
	return l
}

func environment(url, token string) []string {
	return append(os.Environ(), "BRIDGE_URL="+url, "BRIDGE_TOKEN="+token)
}

// agent talks to the bridge like a real one: one JSON message per line.
type agent struct {
	t       *testing.T
	command *exec.Cmd
	input   io.WriteCloser
	output  *bufio.Scanner
	last    int
}

func startAgent(t *testing.T, url string) *agent {
	command := exec.Command(program)
	command.Env = environment(url, "token")
	input, _ := command.StdinPipe()
	output, _ := command.StdoutPipe()
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { command.Process.Kill() })
	return &agent{t: t, command: command, input: input, output: bufio.NewScanner(output)}
}

type answer struct {
	ID     int            `json:"id"`
	Result map[string]any `json:"result"`
	Error  struct{ Code int }
}

func (a *agent) ask(method, params string) answer {
	a.t.Helper()
	a.last++
	fmt.Fprintf(a.input, `{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`+"\n", a.last, method, params)
	var got answer
	if !a.output.Scan() || json.Unmarshal(a.output.Bytes(), &got) != nil || got.ID != a.last {
		a.t.Fatalf("%s got an unexpected answer: %s", method, a.output.Text())
	}
	return got
}

// call uses a tool and returns its text and whether it failed.
func (a *agent) call(name, arguments string) (string, bool) {
	a.t.Helper()
	result := a.ask("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, arguments)).Result
	failed, _ := result["isError"].(bool)
	return result["content"].([]any)[0].(map[string]any)["text"].(string), failed
}

func (a *agent) leave() {
	a.input.Close()
	a.command.Wait()
}

// shells are those an agent may use here to run a command.
func shells() map[string][]string {
	if runtime.GOOS != "windows" {
		return map[string][]string{"sh": {"sh", "-c"}}
	}
	found := map[string][]string{"Windows PowerShell": {"powershell", "-NoProfile", "-Command"}, "PowerShell": {"pwsh", "-NoProfile", "-Command"}}
	// The one of Git, and not the one of WSL.
	if bash := `C:\Program Files\Git\bin\bash.exe`; exec.Command(bash, "--version").Run() == nil {
		found["Git Bash"] = []string{bash, "-c"}
	}
	return found
}

// end is how a command that waited in the background finished.
type end struct {
	code int
	said string
}

func runIn(shell []string, line string) end {
	command := exec.Command(shell[0], append(shell[1:], line)...)
	output, _ := command.CombinedOutput()
	return end{command.ProcessState.ExitCode(), string(output)}
}

func until(t *testing.T, what string, check func() bool) {
	t.Helper()
	for range 300 {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("it never happened: %s", what)
}

func TestOffersWhatTheServerDescribes(t *testing.T) {
	library := openLibrary(t)
	agent := startAgent(t, library.URL+"/lib/")

	hello := agent.ask("initialize", `{"protocolVersion":"2025-06-18"}`).Result
	if hello["protocolVersion"] != "2025-06-18" {
		t.Errorf("another protocol: %v", hello["protocolVersion"])
	}
	if instructions := hello["instructions"].(string); !strings.HasPrefix(instructions, "Lend <books>.\n") || !strings.Contains(instructions, "run this in the background: ") {
		t.Errorf("unexpected instructions: %s", instructions)
	}
	fmt.Fprintln(agent.input, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)

	readOnly := map[string]any{}
	for _, item := range agent.ask("tools/list", `{}`).Result["tools"].([]any) {
		tool := item.(map[string]any)
		readOnly[tool["name"].(string)] = tool["annotations"].(map[string]any)["readOnlyHint"]
	}
	if want := map[string]any{"find_book": true, "lend": false, "wait": true}; !reflect.DeepEqual(readOnly, want) {
		t.Errorf("tools: got %v, want %v", readOnly, want)
	}

	for _, test := range []struct {
		name, arguments, want string
		failed                bool
	}{
		{"find_book", `{"title":"Emma"}`, `"found": "Emma"`, false},
		{"find_book", `{}`, "NO_TITLE: Say which one", true},
		{"burn_book", `{}`, "unknown tool: burn_book", true},
		// The token never follows a redirect.
		{"lend", `{}`, "tried to redirect", true},
		// A tool that is still waiting is asked again by the bridge, not by the agent.
		{"wait", `{}`, `"waits": 3`, false},
	} {
		if got, failed := agent.call(test.name, test.arguments); !strings.Contains(got, test.want) || failed != test.failed {
			t.Errorf("%s %s: got %q (failed: %t), want %q", test.name, test.arguments, got, failed, test.want)
		}
	}
	if code := agent.ask("resources/list", `{}`).Error.Code; code != methodNotFound {
		t.Errorf("unknown methods answer %d", code)
	}
	if library.strange.Load() > 0 {
		t.Error("a request went without its token")
	}
}

func TestWakesUpACommandInTheBackground(t *testing.T) {
	library := openLibrary(t)
	agent := startAgent(t, library.URL+"/lib")
	instructions := agent.ask("initialize", `{}`).Result["instructions"].(string)
	command := regexp.MustCompile(`(?m)in the background: (.+)$`).FindStringSubmatch(instructions)[1]
	if library.streams.Load() != 0 {
		t.Error("the stream is open and nobody listens")
	}

	// It works more than once, and in every shell.
	var anyShell []string
	for name, shell := range shells() {
		anyShell = shell
		woken := make(chan end)
		go func() { woken <- runIn(shell, command) }()
		until(t, "the stream opens from "+name, func() bool { return library.streams.Load() == 1 })
		// The notice arrives in two pieces, after a heartbeat that means nothing.
		library.notices <- "event: heartbeat\ndata: {}\n\nevent: not"
		library.notices <- "ice\ndata: {}\n\n"
		if got := <-woken; got.code != 0 || !strings.Contains(got.said, "something new") {
			t.Errorf("%s was not woken up: %+v", name, got)
		}
		until(t, "the stream closes", func() bool { return library.streams.Load() == 0 })
	}

	// The token stops working: it says so instead of trying forever.
	library.expired.Store(true)
	if got := runIn(anyShell, command); got.code != 1 || !strings.Contains(got.said, "expired or was removed") {
		t.Errorf("an expired token ends with %+v", got)
	}
	agent.leave()
	if got := runIn(anyShell, command); got.code != 1 || !strings.Contains(got.said, "not running") {
		t.Errorf("without a bridge it ends with %+v", got)
	}
	socket := command[strings.LastIndex(command, " listen ")+len(" listen "):]
	if _, err := os.Stat(filepath.Dir(filepath.FromSlash(socket))); !os.IsNotExist(err) {
		t.Error("the private folder is still there")
	}
}

func TestQuotesOnlyWhatNeedsIt(t *testing.T) {
	for path, want := range map[string]string{
		"/home/ana/agent-bridge":         "/home/ana/agent-bridge",
		"C:/Users/ANARUI~1/agent-bridge": "C:/Users/ANARUI~1/agent-bridge",
		"/home/ana ruiz/agent-bridge":    `"/home/ana ruiz/agent-bridge"`,
		"/home/$(whoami)/`id`/a\"b\\c":   "\"/home/\\$(whoami)/\\`id\\`/a\\\"b\\\\c\"",
		"/tmp/a;b":                       `"/tmp/a;b"`,
	} {
		if got := quote(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}

func TestStartsWithoutTheServer(t *testing.T) {
	hello := startAgent(t, "http://127.0.0.1:1").ask("initialize", `{}`).Result
	if instructions := hello["instructions"].(string); !strings.Contains(instructions, "could not be reached") {
		t.Errorf("the agent cannot say what is wrong: %s", instructions)
	}
}

func TestRefusesUnsafeAddresses(t *testing.T) {
	for _, test := range []struct{ url, token, want string }{
		{"", "token", "BRIDGE_URL must"},
		{"nope", "token", "BRIDGE_URL must"},
		{"http://example.com", "token", "must use https"},
		{"https://user:pass@example.com", "token", "plain address"},
		{"https://example.com/?a=1", "token", "plain address"},
		{"file:///etc/passwd", "token", "BRIDGE_URL must"},
		{"https://example.com", "", "BRIDGE_TOKEN is missing"},
	} {
		command := exec.Command(program)
		command.Env = environment(test.url, test.token)
		output, err := command.CombinedOutput()
		if err == nil || !strings.Contains(string(output), test.want) {
			t.Errorf("%q: got %q, want %q", test.url, output, test.want)
		}
	}
}
