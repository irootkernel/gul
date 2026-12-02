package anchors

import (
	"fmt"
	"os"
	"runtime"
)

func descriptorPath(file *os.File) (string, error) {
	path, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", file.Fd()))
	runtime.KeepAlive(file)
	return path, err
}
