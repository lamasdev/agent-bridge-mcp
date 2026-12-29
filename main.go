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
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
)

const version = "0.2.0"

func main() {
	log.SetFlags(0)
	log.SetPrefix("[agent-bridge] ")
	switch {
	case len(os.Args) == 3 && os.Args[1] == "listen":
		os.Exit(waitAtDoor(os.Args[2]))
	case len(os.Args) == 2 && os.Args[1] == "version":
		fmt.Println(version)
	case len(os.Args) == 1:
		if err := serve(); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatal("usage: agent-bridge [listen <socket> | version]")
	}
}

// serve talks to the agent until it leaves.
func serve() error {
	base, err := serverAddress(os.Getenv("BRIDGE_URL"))
	if err != nil {
		return err
	}
	token := os.Getenv("BRIDGE_TOKEN")
	if token == "" {
		return errors.New("BRIDGE_TOKEN is missing")
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}

	server := newServer(base, token)
	bell, err := openDoorbell(server)
	if err != nil {
		return err
	}
	defer bell.close()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	gone := make(chan error, 1)
	go func() {
		listenCommand := fmt.Sprintf("%s listen %s", quote(program), quote(bell.path))
		gone <- newBridge(server, listenCommand, os.Stdout).run(os.Stdin)
	}()

	select {
	case <-stop:
		return nil
	case err := <-gone:
		return err
	}
}
