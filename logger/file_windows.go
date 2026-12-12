package logger

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const logOpenFlags = 0

// Inherit the user's LocalAppData ACL, not a potentially shared TEMP ACL.
func logDirectory() string {
	base, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "gokart-logs")
}

func safeMetadata(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return false
	}
	if !info.IsDir() {
		return true // Validate owner and link count on the opened file handle.
	}
	dir, err := os.Open(logDirectory())
	if err != nil {
		return false
	}
	defer dir.Close()
	return ownedHandle(dir)
}

var getSecurityInfo = syscall.NewLazyDLL("advapi32.dll").NewProc("GetSecurityInfo")

func ownedHandle(file *os.File) bool {
	process, err := syscall.GetCurrentProcess()
	if err != nil {
		return false
	}
	var token syscall.Token
	if syscall.OpenProcessToken(process, syscall.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return false
	}
	var owner *syscall.SID
	var descriptor syscall.Handle
	// SE_FILE_OBJECT, OWNER_SECURITY_INFORMATION. The SID belongs to descriptor.
	status, _, _ := getSecurityInfo.Call(file.Fd(), 1, 1, uintptr(unsafe.Pointer(&owner)), 0, 0, 0, uintptr(unsafe.Pointer(&descriptor)))
	if status != 0 {
		return false
	}
	defer syscall.LocalFree(descriptor)
	if owner == nil {
		return false
	}
	want, err := user.User.Sid.String()
	if err != nil {
		return false
	}
	got, err := owner.String()
	return err == nil && got == want
}

func secureLog(file *os.File) error {
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &info); err != nil {
		return err
	}
	if info.NumberOfLinks != 1 || !ownedHandle(file) {
		return errors.New("unsafe log file ownership or link count")
	}
	return nil
}
