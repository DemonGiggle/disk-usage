package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type node struct {
	Name      string  `json:"name"`
	Path      string  `json:"path"`
	Size      int64   `json:"size"`
	FileBytes int64   `json:"fileBytes"`
	FileCount int64   `json:"fileCount"`
	DirCount  int64   `json:"dirCount"`
	Children  []*node `json:"children,omitempty"`
}

type scanProgress struct {
	Directories int64  `json:"directories"`
	Files       int64  `json:"files"`
	Bytes       int64  `json:"bytes"`
	Errors      int64  `json:"errors"`
	Queued      int64  `json:"queued"`
	Skipped     int64  `json:"skipped"`
	Workers     int    `json:"workers"`
	MaxWorkers  int    `json:"maxWorkers"`
	Drive       string `json:"drive"`
}

type scanJob struct {
	ID         string       `json:"id"`
	Path       string       `json:"path"`
	Status     string       `json:"status"`
	StartedAt  time.Time    `json:"startedAt"`
	FinishedAt *time.Time   `json:"finishedAt,omitempty"`
	DurationMS int64        `json:"durationMs"`
	Progress   scanProgress `json:"progress"`
	Result     *node        `json:"result,omitempty"`
	Error      string       `json:"error,omitempty"`
	Warnings   []string     `json:"warnings,omitempty"`
	Ignored    []string     `json:"ignored,omitempty"`
	Recent     []string     `json:"recentFolders,omitempty"`
	ctx        context.Context
	stop       context.CancelFunc
	mu         sync.RWMutex
}

type scanManager struct {
	mu   sync.RWMutex
	jobs map[string]*scanJob
	seq  atomic.Uint64
}

func newScanManager() *scanManager {
	return &scanManager{jobs: make(map[string]*scanJob)}
}

func (m *scanManager) start(path string, workers int, mode string, ignored []string) *scanJob {
	ctx, cancel := context.WithCancel(context.Background())
	id := fmt.Sprintf("%x-%x", time.Now().UnixMilli(), m.seq.Add(1))
	job := &scanJob{
		ID: id, Path: path, Status: "scanning", StartedAt: time.Now(),
		Ignored: normalizeIgnorePaths(path, ignored), ctx: ctx, stop: cancel,
	}
	m.mu.Lock()
	m.jobs[id] = job
	m.mu.Unlock()
	go job.run(workers, mode)
	return job
}

func (m *scanManager) get(id string) (*scanJob, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job, ok := m.jobs[id]
	return job, ok
}

func (j *scanJob) cancel() {
	j.stop()
}

func (j *scanJob) snapshot() map[string]any {
	j.mu.RLock()
	defer j.mu.RUnlock()
	out := map[string]any{
		"id": j.ID, "path": j.Path, "status": j.Status,
		"startedAt": j.StartedAt, "durationMs": j.DurationMS,
		"progress": j.Progress,
	}
	if j.FinishedAt != nil {
		out["finishedAt"] = j.FinishedAt
	}
	if j.Result != nil {
		out["result"] = j.Result
	}
	if j.Error != "" {
		out["error"] = j.Error
	}
	if len(j.Warnings) > 0 {
		out["warnings"] = append([]string(nil), j.Warnings...)
	}
	out["ignored"] = append([]string(nil), j.Ignored...)
	out["recentFolders"] = append([]string(nil), j.Recent...)
	return out
}

type dirTask struct {
	path string
	n    *node
}

type dirResult struct {
	task      dirTask
	children  []dirTask
	fileBytes int64
	files     int64
	skipped   int64
	err       error
	elapsed   time.Duration
}

func (j *scanJob) run(requested int, mode string) {
	drive := detectDriveType(j.Path)
	if mode == "ssd" || mode == "hdd" {
		drive = mode
	}
	maxWorkers := requested
	if drive == "hdd" && maxWorkers > 2 {
		maxWorkers = 2
	}
	if maxWorkers < 1 {
		maxWorkers = 1
	}

	rootName := filepath.Base(filepath.Clean(j.Path))
	if rootName == string(filepath.Separator) || rootName == "." {
		rootName = j.Path
	}
	root := &node{Name: rootName, Path: j.Path}
	jobs := make(chan dirTask)
	results := make(chan dirResult, requested)
	var workers sync.WaitGroup
	for i := 0; i < requested; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for task := range jobs {
				start := time.Now()
				result := scanDirectory(j.ctx, task, j.Path, j.Ignored)
				result.elapsed = time.Since(start)
				select {
				case results <- result:
				case <-j.ctx.Done():
					return
				}
			}
		}()
	}

	queue := []dirTask{{path: j.Path, n: root}}
	active, target := 0, maxWorkers
	var latency time.Duration
	var samples int
	cancelled := false

	for len(queue) > 0 || active > 0 {
		if j.ctx.Err() != nil {
			cancelled = true
			break
		}
		var send chan dirTask
		var next dirTask
		if len(queue) > 0 && active < target {
			send, next = jobs, queue[0]
		}
		select {
		case send <- next:
			queue = queue[1:]
			active++
		case result := <-results:
			active--
			samples++
			if samples == 1 {
				latency = result.elapsed
			} else {
				latency = (latency*7 + result.elapsed) / 8
			}
			if samples%16 == 0 {
				if latency > 80*time.Millisecond && target > 1 {
					target--
				} else if latency < 15*time.Millisecond && target < maxWorkers {
					target++
				}
			}
			if result.err != nil {
				j.mu.Lock()
				j.Progress.Errors++
				if len(j.Warnings) < 40 {
					j.Warnings = append(j.Warnings, result.task.path+": "+result.err.Error())
				}
				j.mu.Unlock()
			} else {
				result.task.n.FileBytes = result.fileBytes
				result.task.n.FileCount = result.files
				for _, child := range result.children {
					result.task.n.Children = append(result.task.n.Children, child.n)
				}
				queue = append(queue, result.children...)
			}
			j.mu.Lock()
			j.Progress.Directories++
			j.Progress.Files += result.files
			j.Progress.Bytes += result.fileBytes
			j.Progress.Skipped += result.skipped
			j.Progress.Queued = int64(len(queue))
			j.Progress.Workers = target
			j.Progress.MaxWorkers = maxWorkers
			j.Progress.Drive = drive
			j.DurationMS = time.Since(j.StartedAt).Milliseconds()
			if result.err == nil {
				j.recordRecentLocked(result.task.path)
			}
			j.mu.Unlock()
		}
	}
	close(jobs)
	if cancelled {
		j.stop()
	}
	workers.Wait()

	finished := time.Now()
	j.mu.Lock()
	defer j.mu.Unlock()
	j.FinishedAt = &finished
	j.DurationMS = finished.Sub(j.StartedAt).Milliseconds()
	if cancelled {
		j.Status = "cancelled"
		j.Error = errCancelled.Error()
		return
	}
	computeTotals(root)
	j.Result = root
	j.Status = "complete"
}

func (j *scanJob) recordRecentLocked(path string) {
	const recentLimit = 6
	j.Recent = append(j.Recent, path)
	if len(j.Recent) > recentLimit {
		j.Recent = append(j.Recent[:0], j.Recent[len(j.Recent)-recentLimit:]...)
	}
}

func scanDirectory(ctx context.Context, task dirTask, root string, ignored []string) dirResult {
	result := dirResult{task: task}
	entries, err := os.ReadDir(task.path)
	if err != nil {
		result.err = err
		return result
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			result.err = errCancelled
			return result
		}
		path := filepath.Join(task.path, entry.Name())
		if entry.IsDir() {
			if shouldIgnorePath(root, path, ignored) {
				result.skipped++
				continue
			}
			child := &node{Name: entry.Name(), Path: path}
			result.children = append(result.children, dirTask{path: path, n: child})
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		if info.Mode().IsRegular() {
			result.fileBytes += info.Size()
			result.files++
		}
	}
	return result
}

func defaultIgnorePaths() []string {
	return []string{"/proc", "/sys", "/dev", "/run", "/mnt", "/media"}
}

func normalizeIgnorePaths(root string, values []string) []string {
	seen := make(map[string]bool)
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(root, value)
		}
		absolute, err := filepath.Abs(value)
		if err != nil {
			continue
		}
		absolute = filepath.Clean(absolute)
		if !seen[absolute] {
			seen[absolute] = true
			normalized = append(normalized, absolute)
		}
	}
	sort.Strings(normalized)
	return normalized
}

func shouldIgnorePath(root, candidate string, ignored []string) bool {
	candidate = filepath.Clean(candidate)
	if root != "" && candidate == filepath.Clean(root) {
		return false
	}
	for _, ignoredPath := range ignored {
		ignoredPath = filepath.Clean(ignoredPath)
		if candidate == ignoredPath || strings.HasPrefix(candidate, ignoredPath+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func computeTotals(n *node) (int64, int64, int64) {
	n.Size = n.FileBytes
	n.DirCount = int64(len(n.Children))
	files := n.FileCount
	dirs := n.DirCount
	for _, child := range n.Children {
		size, childFiles, childDirs := computeTotals(child)
		n.Size += size
		files += childFiles
		dirs += childDirs
	}
	n.FileCount = files
	n.DirCount = dirs
	sort.Slice(n.Children, func(i, k int) bool {
		return n.Children[i].Size > n.Children[k].Size
	})
	return n.Size, files, dirs
}
