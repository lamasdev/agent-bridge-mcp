package main

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// plain paths mean the same in every shell without quotes.
var plain = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./~-]+$`)

// listenCommand is what an agent leaves in the background. Its shell may be
// Bash or, on Windows, PowerShell, so it is written in a way that both read
// alike: PowerShell would take a quoted program for a text, and Bash would drop
// the backslashes of a path without quotes.
func listenCommand(program, socket string) string {
	return commandLine(program, "listen "+quote(filepath.ToSlash(socket)))
}

// commandLine calls this program from any shell. The rest goes as it is.
func commandLine(program, rest string) string {
	program = quote(filepath.ToSlash(program))
	command := program + " " + rest
	if runtime.GOOS == "windows" && strings.HasPrefix(program, `"`) {
		command += "\n(in PowerShell, write & and a space before it)"
	}
	return command
}

// quote adds quotes only to the paths that need them.
func quote(path string) string {
	if plain.MatchString(path) {
		return path
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(path) + `"`
}
