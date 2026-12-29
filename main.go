// Agent-bridge connects an AI agent (MCP over stdio) with one server.
//
// It knows nothing about that server: the tools, their texts and their
// arguments come from its manifest. Two variables say where it is:
//
//	BRIDGE_URL    where the server answers, e.g. https://example.com/agent
//	BRIDGE_TOKEN  sent as "Authorization: Bearer …", only to that address
//
// "agent-bridge listen <socket>" waits until the server has something new and
// ends. Agents that can run a command in the background use it to be woken up
// without staying busy.
//
// It also works without MCP: "connect" keeps the connection, and then "guide",
// "call" and "listen" are all that an agent with a terminal needs.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
)

const version = "0.4.0"

const usage = `usage:
  agent-bridge                          speak MCP
  agent-bridge connect <name> <phrase>  keep BRIDGE_URL and BRIDGE_TOKEN, and add a skill to Claude Code
  agent-bridge guide                    what the server offers and how to use it
  agent-bridge call <tool> [json | -]   use a tool
  agent-bridge listen [socket]          wait until there is something new
  agent-bridge version`

func main() {
	log.SetFlags(0)
	log.SetPrefix("[agent-bridge] ")
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(arguments []string) error {
	if len(arguments) == 0 {
		return serve()
	}
	switch name, rest := arguments[0], arguments[1:]; {
	case name == "connect" && len(rest) == 2:
		return connect(rest[0], rest[1])
	case name == "guide" && len(rest) == 0:
		return guide()
	case name == "call" && len(rest) == 1:
		return call(rest[0], "{}")
	case name == "call" && len(rest) == 2:
		return call(rest[0], rest[1])
	case name == "listen" && len(rest) == 0:
		os.Exit(listenAlone())
	case name == "listen" && len(rest) == 1:
		os.Exit(waitAtDoor(rest[0]))
	case name == "version" && len(rest) == 0:
		fmt.Println(version)
		return nil
	}
	return errors.New(usage)
}

// serve talks to the agent until it leaves.
func serve() error {
	found, err := fromEnvironment()
	if err != nil {
		return err
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}

	server := newServer(found.URL, found.Token)
	bell, err := openDoorbell(server)
	if err != nil {
		return err
	}
	defer bell.close()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	gone := make(chan error, 1)
	go func() {
		gone <- newBridge(server, listenCommand(program, bell.path), os.Stdout).run(os.Stdin)
	}()

	select {
	case <-stop:
		return nil
	case err := <-gone:
		return err
	}
}
