//go:build !windows

package recfs

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// MountKey implements Devicer: the device number of the path and the mount it
// is under (the longest mount point of /proc/self/mountinfo that holds it).
// The device alone is not enough: Linux refuses a rename between two mounts
// of the same device (a bind mount) with EXDEV too.
func (OS) MountKey(name string) (string, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(name, &st); err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", err
	}
	mp, err := mountPointOf(real)
	if err != nil {
		// Without the mount table a bind mount of the same device cannot be told
		// apart: unknown counts as different (CheckSameFS refuses).
		return "", err
	}
	return fmt.Sprintf("%d:%s", uint64(st.Dev), mp), nil
}

// mountPointOf is the longest mount point that holds p; an error when the
// mount table cannot be read.
func mountPointOf(p string) (string, error) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return "", err
	}
	defer f.Close()
	best := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 {
			continue
		}
		mp := unescapeMount(fields[4])
		if (p == mp || mp == "/" || strings.HasPrefix(p, mp+"/")) && len(mp) >= len(best) {
			best = mp
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return best, nil
}

// unescapeMount undoes mountinfo's octal escapes (\040 for a space, …).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			var v int
			if _, err := fmt.Sscanf(s[i+1:i+4], "%03o", &v); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// RealPath implements RealPather: the path with every link resolved.
func (OS) RealPath(name string) (string, error) { return filepath.EvalSymlinks(name) }
