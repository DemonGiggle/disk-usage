package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed web/*
var webFiles embed.FS

type server struct {
	scans *scanManager
}

func main() {
	addr := envOr("DISK_USAGE_ADDR", "127.0.0.1:8787")
	s := &server{scans: newScanManager()}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/disks", s.disks)
	mux.HandleFunc("/api/scans", s.startScan)
	mux.HandleFunc("/api/scans/", s.scanByID)

	static, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("/", http.FileServer(http.FS(static)))

	log.Printf("Spaceboard is listening on http://%s", addr)
	if err := http.ListenAndServe(addr, logRequests(mux)); err != nil {
		log.Fatal(err)
	}
}

func (s *server) disks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"disks":          listDisks(),
		"defaultIgnores": defaultIgnorePaths(),
	})
}

func (s *server) startScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var input struct {
		Path    string    `json:"path"`
		Workers int       `json:"workers"`
		Mode    string    `json:"mode"`
		Ignore  *[]string `json:"ignore"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid scan request")
		return
	}
	if input.Path == "" {
		input.Path = "/"
	}
	path, err := filepath.Abs(input.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid path")
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !info.IsDir() {
		writeError(w, http.StatusBadRequest, "Path must be a directory")
		return
	}
	if input.Workers == 0 {
		input.Workers = 4
	}
	if input.Workers < 1 || input.Workers > 32 {
		writeError(w, http.StatusBadRequest, "Workers must be between 1 and 32")
		return
	}
	if input.Mode != "" && input.Mode != "auto" && input.Mode != "ssd" && input.Mode != "hdd" {
		writeError(w, http.StatusBadRequest, "Mode must be auto, ssd, or hdd")
		return
	}
	ignored := defaultIgnorePaths()
	if input.Ignore != nil {
		ignored = *input.Ignore
	}
	job := s.scans.start(path, input.Workers, input.Mode, ignored)
	writeJSON(w, http.StatusAccepted, job.snapshot())
}

func (s *server) scanByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/scans/")
	if id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "Scan not found")
		return
	}
	job, ok := s.scans.get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "Scan not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, job.snapshot())
	case http.MethodDelete:
		job.cancel()
		writeJSON(w, http.StatusOK, map[string]string{"status": "cancelling"})
	default:
		w.Header().Set("Allow", "GET, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if envOr("DISK_USAGE_LOG", "0") == "1" {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}

func parseInt(value string, fallback int) int {
	n, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return n
}

var errCancelled = errors.New("scan cancelled")
