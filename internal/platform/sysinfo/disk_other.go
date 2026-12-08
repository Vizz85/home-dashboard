//go:build !unix

package sysinfo

func disk(string) (freeMB, totalMB int) { return 0, 0 }
