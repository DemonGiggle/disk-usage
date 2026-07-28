//go:build !linux

package main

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
	return []diskInfo{{Name: "System disk", Path: "/", Drive: "unknown"}}
}

func detectDriveType(string) string { return "unknown" }
