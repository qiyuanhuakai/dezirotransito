package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func identifyPath(path string) diskIdentity {
	var st unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW|unix.AT_NO_AUTOMOUNT, unix.STATX_INO|unix.STATX_TYPE|unix.STATX_BTIME, &st) != nil || st.Mask&unix.STATX_BTIME == 0 || st.Mode&unix.S_IFMT == unix.S_IFLNK {
		return diskIdentity{}
	}
	return diskIdentity{Volume: uint64(st.Dev_major)<<32 | uint64(st.Dev_minor), Index: st.Ino, Created: st.Btime.Sec*1e9 + int64(st.Btime.Nsec)}
}

// No privileged handles or recursive searches. Only accept an unambiguous
// match in a small original directory, using birth time to reject inode reuse.
func locateIdentity(path string, id diskIdentity) string {
	dir := filepath.Dir(path)
	f, err := os.Open(dir)
	if err != nil {
		return ""
	}
	defer f.Close()
	names, err := f.Readdirnames(513)
	if err != nil || len(names) > 512 {
		return ""
	}
	found := ""
	for _, name := range names {
		candidate := filepath.Join(dir, name)
		if identifyPath(candidate) == id {
			if found != "" {
				return ""
			}
			found = candidate
		}
	}
	return found
}
