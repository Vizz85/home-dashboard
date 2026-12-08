//go:build unix

package sysinfo

import "syscall"

func disk(dir string) (freeMB, totalMB int) {
	var st syscall.Statfs_t
	if dir == "" || syscall.Statfs(dir, &st) != nil {
		return 0, 0
	}
	// Block size and counts are positive and far from overflowing; the
	// conversions are needed because the field types differ between systems.
	bs := uint64(st.Bsize)                                                      //nolint:gosec,unconvert,nolintlint // int64 on Linux, uint32 on macOS
	return int(uint64(st.Bavail) * bs >> 20), int(uint64(st.Blocks) * bs >> 20) //nolint:gosec,unconvert,nolintlint // see above
}
