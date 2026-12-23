package config

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// CREATE_NEW never takes over an existing file. Windows removes our lock
// when the handle closes, even if the launcher exits during a save.
func lockWorkspace(root string) (func(), error) {
	name, err := windows.UTF16PtrFromString(filepath.Join(root, ".couchfusion-config.lock"))
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.DELETE|windows.GENERIC_WRITE, 0, nil,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_TEMPORARY|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if errors.Is(err, windows.ERROR_FILE_EXISTS) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return nil, ErrConfigChanged
	}
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(handle) }, nil
}
