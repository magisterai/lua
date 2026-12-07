package lua_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

func init() {
	lua.StandardLibraries = []lua.Library{library.String, library.Math, library.Table, library.UTF8}
	lua.SystemLibraries = systemLibraries
}

// systemLibraries are the io and os libraries for a test that runs a program written for the
// reference: the machine's own, except that a relative name is a file in directory, nothing is
// read from or written to the terminal, and the program cannot end the test.
func systemLibraries(directory string) []lua.Library {
	inside := func(name string) string {
		if filepath.IsAbs(name) {
			return name
		}
		return filepath.Join(directory, name)
	}
	files, system := library.LocalFiles(), library.LocalSystem()
	files.Open = func(name string, flag int) (library.File, error) {
		if name == "/dev/full" {
			return fullDevice{}, nil
		}
		return os.OpenFile(inside(name), flag, 0o666)
	}
	files.Input, files.Output, files.Error = strings.NewReader(""), io.Discard, io.Discard
	system.Remove = func(name string) error { return os.Remove(inside(name)) }
	system.Rename = func(from, to string) error { return os.Rename(inside(from), inside(to)) }
	system.Exit = nil
	return []lua.Library{library.IO(files), library.OS(system)}
}

// fullDevice is the device of that name on linux, which the reference's tests write to: a file
// with no room for anything.
type fullDevice struct{}

func (fullDevice) Read(buffer []byte) (int, error) { clear(buffer); return len(buffer), nil }
func (fullDevice) Write([]byte) (int, error)       { return 0, syscall.ENOSPC }
func (fullDevice) Seek(int64, int) (int64, error)  { return 0, nil }
func (fullDevice) Close() error                    { return nil }
