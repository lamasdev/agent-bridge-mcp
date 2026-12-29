package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// installed is the program in the folder of a person, with their own settings.
type installed struct {
	program, connection, skill string
	environment                []string
}

func install(t *testing.T, url string) installed {
	t.Helper()
	// A folder with a space, as many have on Windows.
	home := filepath.Join(t.TempDir(), "ana ruiz")
	if err := os.MkdirAll(filepath.Join(home, "assistant"), 0o755); err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	place := filepath.Join(home, "assistant", filepath.Base(program))
	if err := os.WriteFile(place, binary, 0o755); err != nil {
		t.Fatal(err)
	}
	return installed{
		program: place, connection: filepath.Join(home, "assistant", connectionFile), skill: filepath.Join(home, "claude", "skills", "librarian", "SKILL.md"),
		environment: append(environment(url, "token"), "CLAUDE_CONFIG_DIR="+filepath.Join(home, "claude")),
	}
}

func (i installed) run(arguments ...string) end {
	command := exec.Command(i.program, arguments...)
	command.Env = i.environment
	output, _ := command.CombinedOutput()
	return end{command.ProcessState.ExitCode(), string(output)}
}

// after returns the first command under a line of the guide.
func after(t *testing.T, guide, title string) string {
	t.Helper()
	_, rest, found := strings.Cut(guide, title)
	if !found {
		t.Fatalf("the guide does not say %q:\n%s", title, guide)
	}
	return strings.SplitN(strings.TrimSpace(rest), "\n", 2)[0]
}

func TestWorksAsACommandFromAnyFolder(t *testing.T) {
	library := openLibrary(t)
	ana := install(t, library.URL+"/lib")
	if got := ana.run("guide"); got.code == 0 || !strings.Contains(got.said, "not connected yet") {
		t.Errorf("before connecting: %+v", got)
	}
	if got := ana.run("connect", "librarian", "Librarian, wake up"); got.code != 0 {
		t.Fatalf("it did not connect: %+v", got)
	}
	skill, _ := os.ReadFile(ana.skill)
	for _, want := range []string{"---\nname: librarian\ndescription: \"", "Librarian, wake up", " guide\n"} {
		if !strings.Contains(string(skill), want) {
			t.Errorf("the skill does not have %q:\n%s", want, skill)
		}
	}
	if strings.Contains(string(skill), "BRIDGE_TOKEN") || strings.Contains(string(skill), library.URL) {
		t.Error("the skill tells the connection")
	}
	if info, err := os.Stat(ana.connection); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the token is not private: %v %v", info, err)
	}
	// From here on, only what was kept.
	ana.environment = append(os.Environ(), "BRIDGE_URL=", "BRIDGE_TOKEN=")
	guide := ana.run("guide").said
	if !strings.HasPrefix(guide, "Lend <books>.\n") || !strings.Contains(guide, "find_book: Finds a book\n{\"type\":\"object\"}") {
		t.Errorf("unexpected guide:\n%s", guide)
	}
	for _, test := range []struct {
		arguments []string
		want      string
		code      int
	}{
		{[]string{"find_book", `{"title":"L\u0027été"}`}, `"found": "L'été"`, 0},
		{[]string{"find_book"}, "NO_TITLE: Say which one", 1},
		{[]string{"find_book", "Emma"}, "not valid JSON", 1},
		{[]string{"wait"}, `"waits": 3`, 0},
	} {
		if got := ana.run(append([]string{"call"}, test.arguments...)...); got.code != test.code || !strings.Contains(got.said, test.want) {
			t.Errorf("%v: got %+v, want %q", test.arguments, got, test.want)
		}
	}

	listen := after(t, guide, "run this in the background:")
	use := strings.NewReplacer("<tool>", "find_book", `"name": "value"`, `"title": "\u00c1gata"`)
	for name, shell := range shells() {
		title := "with its arguments as JSON:"
		if strings.Contains(name, "PowerShell") {
			title = "as \\uXXXX:"
		}
		command, wait := use.Replace(after(t, guide, title)), listen
		if strings.Contains(name, "PowerShell") {
			// What the guide says about PowerShell and folders with spaces.
			command, wait = strings.Replace(command, `| "`, `| & "`, 1), "& "+wait
		}
		if got := runIn(shell, command); got.code != 0 || !strings.Contains(got.said, `"found": "`) || strings.Contains(got.said, `"found": ""`) {
			t.Errorf("%s cannot use a tool with %s: %+v", name, command, got)
		}
		woken := make(chan end)
		go func() { woken <- runIn(shell, wait) }()
		until(t, "the stream opens from "+name, func() bool { return library.streams.Load() == 1 })
		library.notices <- "event: notice\ndata: {}\n\n"
		if got := <-woken; got.code != 0 || !strings.Contains(got.said, "something new") {
			t.Errorf("%s was not woken up: %+v", name, got)
		}
		until(t, "the stream closes", func() bool { return library.streams.Load() == 0 })
	}
	library.expired.Store(true)
	if got := ana.run("listen"); got.code != 1 || !strings.Contains(got.said, "expired or was removed") {
		t.Errorf("an expired token ends with %+v", got)
	}
}

func TestConnectsWithoutBreakingAnything(t *testing.T) {
	library := openLibrary(t)
	ana := install(t, library.URL+"/lib")
	for _, test := range []struct{ name, phrase, want string }{
		{"../other", "Wake up", "the name can only"},
		{"librarian", "Wake up\nand more", "a short line"},
	} {
		if got := ana.run("connect", test.name, test.phrase); got.code == 0 || !strings.Contains(got.said, test.want) {
			t.Errorf("%q %q: %+v", test.name, test.phrase, got)
		}
	}
	// A skill that somebody else wrote stays as it was.
	os.MkdirAll(filepath.Dir(ana.skill), 0o755)
	os.WriteFile(ana.skill, []byte("mine"), 0o644)
	if got := ana.run("connect", "librarian", "Wake up"); got.code == 0 || !strings.Contains(got.said, "another skill") {
		t.Errorf("it replaced another skill: %+v", got)
	}
	if kept, _ := os.ReadFile(ana.skill); string(kept) != "mine" {
		t.Errorf("the other skill is now %q", kept)
	}
	os.Remove(ana.skill)

	// Its own is replaced, and a refused token changes nothing.
	for range 2 {
		if got := ana.run("connect", "librarian", "Wake up"); got.code != 0 {
			t.Fatalf("connecting again: %+v", got)
		}
	}
	before, _ := os.ReadFile(ana.connection)
	library.expired.Store(true)
	if got := ana.run("connect", "librarian", "Hello"); got.code == 0 || !strings.Contains(got.said, "nothing was changed") {
		t.Errorf("it kept a token that does not work: %+v", got)
	}
	if now, _ := os.ReadFile(ana.connection); string(now) != string(before) {
		t.Error("the previous connection was lost")
	}
}
