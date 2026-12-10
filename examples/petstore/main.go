package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"sync"
)

type pet struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Species string `json:"species"`
}

type store struct {
	mu   sync.Mutex
	pets []pet
}

func main() {
	s := &store{pets: []pet{{"1", "Rex", "dog"}, {"2", "Tom", "cat"}, {"3", "Nemo", "fish"}}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /pets", s.list)
	mux.HandleFunc("POST /pets", s.create)
	mux.HandleFunc("GET /pets/{petId}", s.get)
	log.Println("petstore API on http://127.0.0.1:8799")
	log.Fatal(http.ListenAndServe("127.0.0.1:8799", mux))
}

func (s *store) list(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.pets
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n >= 0 && n < len(out) {
		out = out[:n]
	}
	writeJSON(w, http.StatusOK, map[string]any{"pets": out})
}

func (s *store) create(w http.ResponseWriter, r *http.Request) {
	var p pet
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil || p.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p.ID = strconv.Itoa(len(s.pets) + 1)
	s.pets = append(s.pets, p)
	writeJSON(w, http.StatusCreated, p)
}

func (s *store) get(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.pets {
		if p.ID == r.PathValue("petId") {
			writeJSON(w, http.StatusOK, p)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "no pet with that id"})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
