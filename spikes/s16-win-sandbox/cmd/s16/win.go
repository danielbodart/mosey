//go:build windows

package main

// The Win32 pieces that golang.org/x/sys/windows v0.50.0 does not have.
// Every struct and constant here comes from the Windows SDK headers'
// documented layout (winnt.h, winbase.h, processthreadsapi.h,
// userenv.h), as published on learn.microsoft.com [doc].

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modadvapi32 = windows.NewLazySystemDLL("advapi32.dll")
	moduserenv  = windows.NewLazySystemDLL("userenv.dll")
	modkernel32 = windows.NewLazySystemDLL("kernel32.dll")
	moduser32   = windows.NewLazySystemDLL("user32.dll")

	procCreateRestrictedToken    = modadvapi32.NewProc("CreateRestrictedToken")
	procCreateAppContainerProf   = moduserenv.NewProc("CreateAppContainerProfile")
	procDeleteAppContainerProf   = moduserenv.NewProc("DeleteAppContainerProfile")
	procDeriveAppContainerSid    = moduserenv.NewProc("DeriveAppContainerSidFromAppContainerName")
	procGetAppContainerFolder    = moduserenv.NewProc("GetAppContainerFolderPath")
	procGetProcessMitigationPol  = modkernel32.NewProc("GetProcessMitigationPolicy")
	modkernelbase                = windows.NewLazySystemDLL("kernelbase.dll")
	procDeriveCapabilitySids     = modkernelbase.NewProc("DeriveCapabilitySidsFromName")
	procOpenClipboard            = moduser32.NewProc("OpenClipboard")
	procCloseClipboard           = moduser32.NewProc("CloseClipboard")
	procEnumWindows              = moduser32.NewProc("EnumWindows")
	procGetForegroundWindow      = moduser32.NewProc("GetForegroundWindow")
	procOpenInputDesktop         = moduser32.NewProc("OpenInputDesktop")
	procCloseDesktop             = moduser32.NewProc("CloseDesktop")
	procGetAsyncKeyState         = moduser32.NewProc("GetAsyncKeyState")
	procGetProcessWindowStation  = moduser32.NewProc("GetProcessWindowStation")
	procGetUserObjectInformation = moduser32.NewProc("GetUserObjectInformationW")
)

// Process-thread attributes (processthreadsapi.h / winbase.h).
const (
	procThreadAttributeSecurityCapabilities = 0x00020009
	procThreadAttributeMitigationPolicy     = 0x00020007
	procThreadAttributeChildProcessPolicy   = 0x0002000E
	procThreadAttributeAllAppPackagesPolicy = 0x0002000F
	procThreadAttributeJobList              = 0x0002000D

	processCreationChildProcessRestricted        = 0x01
	processCreationAllApplicationPackagesOptOut  = 0x01
	disableMaxPrivilege                          = 0x1
	tokenIsAppContainer                          = 29
	processMitigationDynamicCodePolicyClass      = 2
	processMitigationSystemCallDisablePolicyClas = 4
)

// Mitigation policy bits: the first DWORD64 of
// PROC_THREAD_ATTRIBUTE_MITIGATION_POLICY (winbase.h). Each is a two-bit
// field; ALWAYS_ON is 1 in that field.
var mitigations1 = map[string]uint64{
	"dep":                1 << 0,
	"sehop":              1 << 2,
	"force-relocate":     1 << 8,
	"heap-terminate":     1 << 12,
	"bottom-up-aslr":     1 << 16,
	"high-entropy-aslr":  1 << 20,
	"strict-handle":      1 << 24,
	"win32k-disable":     1 << 28,
	"ext-point-disable":  1 << 32,
	"no-dynamic-code":    1 << 36,
	"cfg":                1 << 40,
	"ms-signed-only":     1 << 44,
	"font-disable":       1 << 48,
	"no-remote-images":   1 << 52,
	"no-low-label-image": 1 << 56,
	"prefer-system32":    1 << 60,
}

// The second DWORD64 (MITIGATION_POLICY2).
var mitigations2 = map[string]uint64{
	"loader-integrity":    1 << 4,
	"strict-cfg":          1 << 8,
	"module-tamper":       1 << 12,
	"restrict-ibp":        1 << 16,
	"ssbd":                1 << 24,
	"cet-shadow-stack":    1 << 28,
	"cet-strict":          (1 << 28) | (1 << 32),
	"restrict-core-share": 1 << 52,
	"fsctl-disable":       1 << 56,
}

// securityCapabilities is SECURITY_CAPABILITIES (winnt.h).
type securityCapabilities struct {
	AppContainerSid *windows.SID
	Capabilities    *windows.SIDAndAttributes
	CapabilityCount uint32
	Reserved        uint32
}

func createRestrictedToken(existing windows.Token, flags uint32, disable []windows.SIDAndAttributes, restrict []windows.SIDAndAttributes) (windows.Token, error) {
	var out windows.Token
	var pd, pr *windows.SIDAndAttributes
	if len(disable) > 0 {
		pd = &disable[0]
	}
	if len(restrict) > 0 {
		pr = &restrict[0]
	}
	r, _, e := procCreateRestrictedToken.Call(uintptr(existing), uintptr(flags),
		uintptr(len(disable)), uintptr(unsafe.Pointer(pd)),
		0, 0,
		uintptr(len(restrict)), uintptr(unsafe.Pointer(pr)),
		uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return 0, fmt.Errorf("CreateRestrictedToken: %w", e)
	}
	return out, nil
}

// hresult turns an HRESULT into an error, nil for S_OK.
func hresult(r uintptr) error {
	if int32(r) >= 0 {
		return nil
	}
	return fmt.Errorf("HRESULT 0x%08x", uint32(r))
}

// hrAlreadyExists is HRESULT_FROM_WIN32(ERROR_ALREADY_EXISTS).
const hrAlreadyExists = 0x800700B7

func createAppContainerProfile(name string) (*windows.SID, error) {
	n, _ := windows.UTF16PtrFromString(name)
	var sid *windows.SID
	r, _, _ := procCreateAppContainerProf.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	if uint32(r) == hrAlreadyExists {
		return deriveAppContainerSid(name)
	}
	if err := hresult(r); err != nil {
		return nil, fmt.Errorf("CreateAppContainerProfile: %w", err)
	}
	return sid, nil
}

func deleteAppContainerProfile(name string) error {
	n, _ := windows.UTF16PtrFromString(name)
	r, _, _ := procDeleteAppContainerProf.Call(uintptr(unsafe.Pointer(n)))
	if err := hresult(r); err != nil {
		return fmt.Errorf("DeleteAppContainerProfile: %w", err)
	}
	return nil
}

func deriveAppContainerSid(name string) (*windows.SID, error) {
	n, _ := windows.UTF16PtrFromString(name)
	var sid *windows.SID
	r, _, _ := procDeriveAppContainerSid.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&sid)))
	if err := hresult(r); err != nil {
		return nil, fmt.Errorf("DeriveAppContainerSidFromAppContainerName: %w", err)
	}
	return sid, nil
}

func appContainerFolder(sid *windows.SID) (string, error) {
	s, _ := windows.UTF16PtrFromString(sid.String())
	var p *uint16
	r, _, _ := procGetAppContainerFolder.Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(&p)))
	if err := hresult(r); err != nil {
		return "", fmt.Errorf("GetAppContainerFolderPath: %w", err)
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p), nil
}

// setIntegrity lowers a token's integrity level to the given label SID
// (S-1-16-4096 low, S-1-16-0 untrusted).
func setIntegrity(t windows.Token, label string) error {
	sid, err := windows.StringToSid(label)
	if err != nil {
		return err
	}
	tml := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: sid, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(t, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&tml)), tml.Size()); err != nil {
		return fmt.Errorf("SetTokenInformation(TokenIntegrityLevel): %w", err)
	}
	return nil
}

// deriveCapabilitySid gives the capability SID (not the group SID) for a
// capability name such as "registryRead".
func deriveCapabilitySid(name string) (*windows.SID, error) {
	n, _ := windows.UTF16PtrFromString(name)
	var groups, sids **windows.SID
	var ng, ns uint32
	r, _, e := procDeriveCapabilitySids.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&groups)), uintptr(unsafe.Pointer(&ng)), uintptr(unsafe.Pointer(&sids)), uintptr(unsafe.Pointer(&ns)))
	if r == 0 {
		return nil, fmt.Errorf("DeriveCapabilitySidsFromName(%s): %w", name, e)
	}
	if ns == 0 {
		return nil, fmt.Errorf("DeriveCapabilitySidsFromName(%s): no SID", name)
	}
	return (*sids).Copy()
}
