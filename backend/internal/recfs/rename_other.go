//go:build !linux

package recfs

func renameNoReplace(from, to string) error { return renameAfterLook(from, to) }
