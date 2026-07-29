<div align="center">

# Spaceboard

**A fast, private, and responsive disk-usage explorer.**

Scan local storage with bounded concurrency, identify the largest directories,
and navigate usage through an interactive treemap or folder tree.

</div>

![Spaceboard application overview](docs/spaceboard-overview.png)

## Overview

Spaceboard is a self-contained local web application for investigating disk
usage. A Go service performs filesystem scans and serves an embedded,
dependency-free interface. Scan results remain on the machine running the
application.

The interface is designed to answer two questions quickly:

1. Which folders consume the most space?
2. What is using space inside a selected folder?

Select a treemap tile, tree row, breadcrumb, or ranked folder to move through
the result without starting another scan.

## Features

- Interactive treemap and folder-tree visualizations
- Breadcrumb navigation and largest-folder rankings
- Responsive desktop and mobile layouts with light and dark themes
- Live directory, file, byte, queue, and skipped-path statistics
- Cancellable background scans with recent-folder activity
- Persistent, editable exclusion paths
- Automatic Linux rotational-media detection
- Bounded worker pool with latency-based adaptive throttling
- Graceful permission-error handling
- Single Go binary with embedded HTML, CSS, and JavaScript
- No third-party runtime dependencies

## Quick start

### Requirements

- Go 1.22 or later
- Linux for automatic SSD/HDD detection

Other operating systems can run the application, but storage media will be
reported as `unknown` and the configured worker limit will be used.

### Run from source

```bash
git clone https://github.com/DemonGiggle/disk-usage.git
cd disk-usage
make run
```

Open [http://127.0.0.1:8787](http://127.0.0.1:8787).

### Build

```bash
make build
./spaceboard
```

The resulting binary contains the complete frontend.

### Configuration

| Environment variable | Default | Description |
| --- | --- | --- |
| `DISK_USAGE_ADDR` | `127.0.0.1:8787` | HTTP listen address |
| `DISK_USAGE_LOG` | `0` | Set to `1` to enable request logging |

For example:

```bash
DISK_USAGE_ADDR=0.0.0.0:8787 DISK_USAGE_LOG=1 make run
```

Binding to a non-loopback address exposes filesystem scan capabilities to the
network. Only do this on a trusted network with appropriate host-level access
controls.

## Scanning model

### Bounded concurrency

Spaceboard uses a coordinator-owned directory queue and a bounded worker pool.
Recursive discovery never creates an unbounded number of goroutines.

The default requested limit is four workers:

| Media profile | Effective maximum |
| --- | ---: |
| SSD / fast storage | Requested worker limit |
| Mechanical drive | 2 workers |
| Unknown | Requested worker limit |

Every 16 completed directories, Spaceboard evaluates an exponentially weighted
average of directory-read latency:

- Above approximately 80 ms, concurrency is reduced.
- Below approximately 15 ms, concurrency is gradually restored.

The requested limit is always an upper bound.

### Automatic media detection

On Linux, Spaceboard resolves the selected path to its block-device
`major:minor` identifier, follows `/sys/dev/block/<major>:<minor>`, and reads
`queue/rotational`:

- `1` indicates rotational media.
- `0` indicates non-rotational media.
- Missing metadata produces an `unknown` result.

Virtual disks, RAID controllers, USB bridges, containers, and WSL may report
inaccurate rotational metadata. Use the media-profile selector to override the
detected value when necessary.

### Exclusions

The following paths are excluded by default:

```text
/proc
/sys
/dev
/run
/mnt
/media
```

Exclusions can be added or removed before a scan. Absolute paths are used as
written; relative paths are resolved from the selected scan root. The browser
preserves the edited list between launches. Selecting an excluded path as the
scan root still scans that directory, while matching descendants remain
excluded.

Symbolic links are not followed, preventing traversal loops. Unreadable
directories are recorded and skipped without terminating the scan.

## Development

```bash
make test
```

The test target runs the Go race detector. Additional verification:

```bash
GO111MODULE=off go vet ./...
node --check web/app.js
```

The project intentionally uses only the Go standard library and browser-native
APIs.

## Project layout

```text
.
├── main.go             HTTP server and API handlers
├── scanner.go          Scan jobs, worker pool, and aggregation
├── disks_linux.go      Linux disk discovery and media detection
├── disks_other.go      Portable fallback
├── web/                Embedded application interface
├── docs/               Documentation assets
└── scanner_test.go     Scanner and concurrency tests
```

## Security and privacy

Spaceboard does not upload scan results or require an external service. The
server can inspect any directory readable by its operating-system process, so
it binds to localhost by default. Running as root is neither required nor
recommended.
