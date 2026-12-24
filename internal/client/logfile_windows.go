package client

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// openLogFile opens path for append, as os.OpenFile does, but shares
// delete as well as read and write. os.OpenFile does not share delete,
// so while another mosey holds client.log open, no rename of it can
// succeed, and the log never rotates and grows without bound
// [Microsoft: CreateFileW, dwShareMode]. With FILE_SHARE_DELETE every
// mosey's handle lets the others rename the file. A new file gets the
// default ACL of %LOCALAPPDATA%, which is the user's own.
func openLogFile(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	h, err := windows.CreateFile(p,
		// The rights of os.OpenFile's O_WRONLY|O_APPEND, and the
		// attributes for Stat. FILE_APPEND_DATA without FILE_WRITE_DATA
		// makes every write go to the end, as O_APPEND does.
		windows.FILE_APPEND_DATA|windows.FILE_READ_ATTRIBUTES|windows.FILE_WRITE_ATTRIBUTES|
			windows.FILE_WRITE_EA|windows.STANDARD_RIGHTS_WRITE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// rotateLogFile moves path to path.1. It first removes path.1: that file
// can be open in another mosey, which still appends to it, and a rename
// does not replace an open file. The handle shares delete
// (openLogFile), so the remove succeeds. A rename that then fails
// leaves the log where it was, and Write tries again later.
func rotateLogFile(path string) error {
	if err := os.Remove(path + ".1"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(path, path+".1")
}
