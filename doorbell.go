package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	firstPause   = time.Second
	longestPause = time.Minute
)

// What a waiting command hears.
const (
	somethingNew = "new"
	tokenRefused = "closed"
)

// doorbell wakes up the commands that wait in the background. The live stream
// is only open while there is one.
type doorbell struct {
	path     string
	folder   string
	server   *server
	listener net.Listener

	mu        sync.Mutex
	waiting   map[net.Conn]bool
	following bool
	hangUp    context.CancelFunc
}

// openDoorbell creates the private socket where "listen" commands wait.
func openDoorbell(s *server) (*doorbell, error) {
	folder, err := os.MkdirTemp("", "bridge-")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(folder, "s")
	listener, err := net.Listen("unix", path)
	if err != nil {
		os.RemoveAll(folder)
		return nil, err
	}
	d := &doorbell{path: path, folder: folder, server: s, listener: listener, waiting: map[net.Conn]bool{}, hangUp: func() {}}
	go d.open()
	return d, nil
}

func (d *doorbell) open() {
	for {
		visitor, err := d.listener.Accept()
		if err != nil {
			return
		}
		d.mu.Lock()
		d.waiting[visitor] = true
		if !d.following {
			d.following = true
			go d.follow()
		}
		d.mu.Unlock()
		go d.stay(visitor)
	}
}

// stay notices when a command leaves on its own.
func (d *doorbell) stay(visitor net.Conn) {
	io.Copy(io.Discard, visitor)
	visitor.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.waiting, visitor)
	if len(d.waiting) == 0 {
		d.hangUp()
	}
}

// follow keeps the live stream open while somebody waits.
func (d *doorbell) follow() {
	pause := firstPause
	for {
		ctx, hangUp := context.WithCancel(context.Background())
		d.mu.Lock()
		if len(d.waiting) == 0 {
			d.following = false
			d.mu.Unlock()
			hangUp()
			return
		}
		d.hangUp = hangUp
		d.mu.Unlock()

		since := time.Now()
		err := d.server.listen(ctx, func() { d.ring(somethingNew) })
		switch {
		case refused(err):
			d.ring(tokenRefused)
		case err != nil && ctx.Err() == nil:
			log.Printf("the live stream stopped: %v", err)
		}
		// It lasted a while, so it was working: try again soon.
		if time.Since(since) > longestPause {
			pause = firstPause
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
			pause = min(pause*2, longestPause)
		}
		hangUp()
	}
}

// ring tells everybody the same and lets them go.
func (d *doorbell) ring(message string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for visitor := range d.waiting {
		fmt.Fprintln(visitor, message)
		visitor.Close()
		delete(d.waiting, visitor)
	}
	d.hangUp()
}

func (d *doorbell) close() {
	d.listener.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	for visitor := range d.waiting {
		visitor.Close()
	}
	d.hangUp()
	os.RemoveAll(d.folder)
}

// waitAtDoor is what "listen" runs. It leaves with a reason the agent can act
// on, and says with its exit code whether there is something to read.
func waitAtDoor(path string) int {
	heard := ""
	if door, err := net.Dial("unix", filepath.FromSlash(path)); err == nil {
		message, _ := io.ReadAll(door)
		heard = strings.TrimSuffix(string(message), "\n")
	}
	return leave(heard)
}

func leave(heard string) int {
	switch heard {
	case somethingNew:
		fmt.Println("There is something new. Read it, act on it, answer, and listen again.")
		return 0
	case tokenRefused:
		fmt.Println("The connection expired or was removed. It has to be created again.")
	default:
		fmt.Println("The bridge is not running any more.")
	}
	return 1
}
