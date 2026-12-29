package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// replace puts the file tmp in the place of path, in one step: a reader
// of path sees the old file or the new one, never neither. tmp must be in
// the directory of path.
//
// os.Rename is not enough on Windows. Go 1.27 implements it with
// MoveFileEx(MOVEFILE_REPLACE_EXISTING) (internal/syscall/windows.Rename),
// and that rename keeps the classic NT rule: "A file cannot be renamed if
// a file with the same name exists and has open handles" (Microsoft
// Learn, FILE_RENAME_INFORMATION, "Special rules for renaming open
// files"). MoveFileEx renames through a handle to the source, so for a
// short time the file at path has an open handle. When two readers keep
// one screen file (scripts/gui-smoke.sh, follow), the rename of one then
// fails with ERROR_ACCESS_DENIED (CI run 52513411214).
//
// FILE_RENAME_POSIX_SEMANTICS with FILE_RENAME_REPLACE_IF_EXISTS removes
// that rule: it allows "replacing a file even if there are existing
// handles to it", and "existing handles to the replaced file continue to
// be valid" (same page). This is the rename(2) semantics that Unix gives.
// The FileRenameInformationEx class needs Windows 10 1709 (Microsoft
// Learn, wdm.h FILE_INFORMATION_CLASS). Go's own os.Root.Rename uses the
// same class and flags (internal/syscall/windows.Renameat).
//
// There is no fall back to the classic rename for a file system without
// POSIX semantics (FAT, for example): that would bring back the failure
// above. Such a file system gives an error here instead.
//
// The source handle shares delete access, so the next replace of path can
// take this file away while the handle is open.
func replace(tmp, path string) error {
	if filepath.Dir(tmp) != filepath.Dir(path) {
		return &os.LinkError{Op: "rename", Old: tmp, New: path, Err: fmt.Errorf("%s is not in the directory of %s", tmp, path)}
	}
	from, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: tmp, New: path, Err: err}
	}
	h, err := windows.CreateFile(from, windows.DELETE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: tmp, New: path, Err: err}
	}
	defer windows.CloseHandle(h)

	// A simple file name with no RootDirectory renames the file in its own
	// directory (FILE_RENAME_INFORMATION, Remarks). The name needs no
	// terminating NUL: FileNameLength gives its length in bytes.
	name, err := windows.UTF16FromString(filepath.Base(path))
	if err != nil {
		return &os.LinkError{Op: "rename", Old: tmp, New: path, Err: err}
	}
	name = name[:len(name)-1]
	size := unsafe.Offsetof(fileRenameInformationEx{}.FileName) + uintptr(len(name))*2
	size = max(size, unsafe.Sizeof(fileRenameInformationEx{}))
	// []uint64 gives the 8-byte alignment that the HANDLE field needs.
	buf := make([]uint64, (size+7)/8)
	info := (*fileRenameInformationEx)(unsafe.Pointer(&buf[0]))
	info.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	info.FileNameLength = uint32(len(name) * 2)
	copy(unsafe.Slice(&info.FileName[0], len(name)), name)
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtSetInformationFile(h, &iosb, (*byte)(unsafe.Pointer(&buf[0])), uint32(size), fileRenameInformationExClass)
	if st, ok := err.(windows.NTStatus); ok {
		err = st.Errno()
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: tmp, New: path, Err: err}
	}
	return nil
}

// fileRenameInformationEx is FILE_RENAME_INFORMATION as the
// FileRenameInformationEx class reads it: Flags in place of
// ReplaceIfExists (Microsoft Learn, ntifs.h FILE_RENAME_INFORMATION).
// FileName runs on past the end of the struct.
type fileRenameInformationEx struct {
	Flags          uint32
	RootDirectory  windows.Handle
	FileNameLength uint32
	FileName       [1]uint16
}

// fileRenameInformationExClass is FileRenameInformationEx in the
// FILE_INFORMATION_CLASS enumeration (Microsoft Learn, wdm.h
// FILE_INFORMATION_CLASS). golang.org/x/sys/windows v0.50.0 does not name
// it; Go's internal/syscall/windows uses the same value.
const fileRenameInformationExClass = 65
