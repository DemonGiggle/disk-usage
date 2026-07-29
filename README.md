# Spaceboard

Spaceboard is a local, responsive disk-usage analyzer. It scans a folder with a
bounded worker pool and displays the result as both a drill-down treemap and a
sortable-by-size folder tree.

## Run

```bash
make run
```

Open <http://127.0.0.1:8787>. To listen on another address:

```bash
DISK_USAGE_ADDR=0.0.0.0:8787 make run
```

`go run .` also works with a standard Go 1.22+ installation. The Make targets
disable module mode because Spaceboard has no third-party dependencies and this
also supports Go installations with an incomplete module-mode standard-library
index.

## Scanner behavior

- Four workers by default; the API accepts a limit from 1–32.
- Mechanical drives are capped at two concurrent directory reads.
- An exponentially weighted directory-latency signal lowers concurrency when
  metadata operations become slow and restores it when the device recovers.
- Directory discovery is coordinator-owned, so the queue and goroutine count
  stay bounded instead of recursively spawning work.
- `/proc`, `/sys`, `/dev`, `/run`, `/mnt`, and `/media` are ignored by default.
  The list is editable before every scan; custom relative paths are resolved
  from the selected scan root, and browser storage preserves edits across
  launches.
- Live progress shows a bounded history of recently scanned folders. Completed
  results identify the scan root, excluded subtrees, and total folder coverage.
- Symbolic links are counted neither as files nor traversed, preventing loops.
- Permission errors are recorded and surfaced without aborting the scan.

The service binds to localhost by default because the scan API can inspect any
directory readable by the process.
