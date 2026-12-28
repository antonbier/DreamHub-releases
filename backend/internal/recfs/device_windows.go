//go:build windows

package recfs

// MountKey implements Devicer on the demo build: one file system.
func (OS) MountKey(string) (string, error) { return "local", nil }

// RealPath implements RealPather on the demo build: the path as it is.
func (OS) RealPath(name string) (string, error) { return name, nil }
