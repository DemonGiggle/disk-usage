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
	first := scanDirectory(context.Background(), dirTask{path: root, n: rootNode})
	if first.err != nil || first.fileBytes != 10 || len(first.children) != 1 {
		t.Fatalf("unexpected root result: %+v", first)
	}
	rootNode.FileBytes, rootNode.FileCount = first.fileBytes, first.files
	childResult := scanDirectory(context.Background(), first.children[0])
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
	job := newScanManager().start(root, 4, "ssd")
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

func mustWrite(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}
