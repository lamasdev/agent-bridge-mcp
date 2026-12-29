// Library is the smallest server the bridge can talk to: an imaginary library
// with one tool. Run it with "go run ./examples/library" and connect to it as
// the README says.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

const token = "library-token"

var books = []string{"Emma", "Middlemarch", "Persuasion", "Villette"}

type object map[string]any

var manifest = object{
	"name":         "Library",
	"instructions": "You help people find books in a small library.",
	"tools": []object{{
		"name":        "find_book",
		"description": "Finds books by part of their title.",
		"inputSchema": object{
			"type":       "object",
			"properties": object{"title": object{"type": "string"}},
			"required":   []string{"title"},
		},
		"readOnly": true,
	}},
}

func ok(w http.ResponseWriter, data any) {
	json.NewEncoder(w).Encode(object{"success": true, "data": data, "error": nil})
}

func fail(w http.ResponseWriter, status int, code, message string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(object{"success": false, "data": nil, "error": object{"code": code, "message": message}})
}

func findBook(w http.ResponseWriter, r *http.Request) {
	var input struct{ Title string }
	if json.NewDecoder(r.Body).Decode(&input) != nil || input.Title == "" {
		fail(w, http.StatusBadRequest, "NO_TITLE", "Say which book")
		return
	}
	found := []string{}
	for _, book := range books {
		if strings.Contains(strings.ToLower(book), strings.ToLower(input.Title)) {
			found = append(found, book)
		}
	}
	ok(w, object{"found": found})
}

func main() {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /manifest", func(w http.ResponseWriter, r *http.Request) { ok(w, manifest) })
	routes.HandleFunc("POST /tools/find_book", findBook)
	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			fail(w, http.StatusUnauthorized, "INVALID_TOKEN", "Ask the library for another token")
			return
		}
		routes.ServeHTTP(w, r)
	})
	log.Print("The library is open at http://localhost:4000")
	log.Fatal(http.ListenAndServe("localhost:4000", guarded))
}
