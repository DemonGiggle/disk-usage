//go:build linux

package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type diskInfo struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Filesystem string `json:"filesystem"`
	Total      uint64 `json:"total"`
	Used       uint64 `json:"used"`
	Free       uint64 `json:"free"`
	Drive      string `json:"drive"`
}

func listDisks() []diskInfo {
	file, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return []diskInfo{diskForPath("/")}
	}
	defer file.Close()
	var disks []diskInfo
	seen := map[string]bool{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		separator := -1
		for i, field := range fields {
			if field == "-" {
				separator = i
				break
			}
		}
		if separator < 0 || separator+2 >= len(fields) || len(fields) < 5 {
			continue
		}
		mount := unescapeMount(fields[4])
		source := fields[separator+2]
		if mount != "/" && !strings.HasPrefix(source, "/dev/") {
			continue
		}
		if seen[mount] {
			continue
		}
		seen[mount] = true
		disk := diskForPath(mount)
		disk.Filesystem = source
		disks = append(disks, disk)
	}
	if len(disks) == 0 {
		disks = append(disks, diskForPath("/"))
	}
	return disks
}

func diskForPath(path string) diskInfo {
	disk := diskInfo{Name: filepath.Base(path), Path: path, Drive: detectDriveType(path)}
	if path == "/" {
		disk.Name = "System disk"
	}
	var stat syscall.Statfs_t
	if syscall.Statfs(path, &stat) == nil {
		disk.Total = stat.Blocks * uint64(stat.Bsize)
		disk.Free = stat.Bavail * uint64(stat.Bsize)
		disk.Used = disk.Total - stat.Bfree*uint64(stat.Bsize)
	}
	return disk
}

func detectDriveType(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "unknown"
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "unknown"
	}
	dev := uint64(stat.Dev)
	major := ((dev >> 8) & 0xfff) | ((dev >> 32) &^ 0xfff)
	minor := (dev & 0xff) | ((dev >> 12) &^ 0xff)
	device := filepath.Join("/sys/dev/block", strconv.FormatUint(major, 10)+":"+strconv.FormatUint(minor, 10))
	resolved, err := filepath.EvalSymlinks(device)
	if err != nil {
		return "unknown"
	}
	for current := resolved; strings.HasPrefix(current, "/sys/"); current = filepath.Dir(current) {
		data, readErr := os.ReadFile(filepath.Join(current, "queue", "rotational"))
		if readErr == nil {
			if strings.TrimSpace(string(data)) == "1" {
				return "hdd"
			}
			return "ssd"
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	return "unknown"
}

func unescapeMount(value string) string {
	replacer := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return replacer.Replace(value)
}
