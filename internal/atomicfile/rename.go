package atomicfile

// Replace atomically publishes oldpath at newpath, retrying the transient
// sharing violations Windows returns when another process has newpath open.
func Replace(oldpath, newpath string) error {
	return replaceFile(oldpath, newpath)
}
