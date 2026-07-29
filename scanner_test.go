package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScanDirectoryAndTotals(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "one.txt"), 10)
	if err := os.Mkdir(filepath.Join(root, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, "child", "two.txt"), 25)

	rootNode := &node{Name: "root", Path: root}
	first := scanDirectory(context.Background(), dirTask{path: root, n: rootNode}, root, nil)
	if first.err != nil || first.fileBytes != 10 || len(first.children) != 1 {
		t.Fatalf("unexpected root result: %+v", first)
	}
	rootNode.FileBytes, rootNode.FileCount = first.fileBytes, first.files
	childResult := scanDirectory(context.Background(), first.children[0], root, nil)
	child := first.children[0].n
	child.FileBytes, child.FileCount = childResult.fileBytes, childResult.files
	rootNode.Children = []*node{child}

	size, files, dirs := computeTotals(rootNode)
	if size != 35 || files != 2 || dirs != 1 {
		t.Fatalf("got size=%d files=%d dirs=%d", size, files, dirs)
	}
}

func TestManagerCompletesScan(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "data.bin"), 64)
	job := newScanManager().start(root, 4, "ssd", nil)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snapshot := job.snapshot()
		if snapshot["status"] == "complete" {
			if job.Result == nil || job.Result.Size != 64 {
				t.Fatalf("unexpected result: %+v", job.Result)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("scan did not complete")
}

func TestScanHonorsIgnoreList(t *testing.T) {
	root := t.TempDir()
	kept := filepath.Join(root, "kept")
	ignored := filepath.Join(root, "ignored")
	for _, dir := range []string{kept, ignored} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(kept, "keep.bin"), 20)
	mustWrite(t, filepath.Join(ignored, "skip.bin"), 40)

	job := newScanManager().start(root, 4, "ssd", []string{"ignored"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if job.snapshot()["status"] == "complete" {
			if job.Result.Size != 20 {
				t.Fatalf("ignored content was counted: size=%d", job.Result.Size)
			}
			if job.Progress.Skipped != 1 {
				t.Fatalf("expected one skipped subtree, got %d", job.Progress.Skipped)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("scan did not complete")
}

func TestIgnoreNormalizationAndMatching(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "data")
	ignored := normalizeIgnorePaths(root, []string{"cache", "/proc", " cache "})
	if len(ignored) != 2 {
		t.Fatalf("unexpected normalized ignores: %#v", ignored)
	}
	if !shouldIgnorePath(root, filepath.Join(root, "cache", "nested"), ignored) {
		t.Fatal("expected nested ignored path to match")
	}
	if shouldIgnorePath("/proc", "/proc", ignored) {
		t.Fatal("explicitly selected root must remain scannable")
	}
}

func TestRecentFolderHistoryIsBounded(t *testing.T) {
	job := &scanJob{}
	for i := 0; i < 10; i++ {
		job.recordRecentLocked(filepath.Join("/scan", string(rune('a'+i))))
	}
	if len(job.Recent) != 6 {
		t.Fatalf("expected six recent folders, got %d", len(job.Recent))
	}
	if job.Recent[0] != "/scan/e" || job.Recent[5] != "/scan/j" {
		t.Fatalf("unexpected recent history: %#v", job.Recent)
	}
}

func mustWrite(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}
