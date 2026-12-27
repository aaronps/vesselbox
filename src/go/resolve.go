// Copyright 2026 Aaron Perez Sanchez <aaronperezsanchez@hotmail.com>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

// In-root resolution of tenant mount sources.

package main

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

const (
	// O_PATH is missing from the syscall package on some architectures; the
	// value is the same on every Linux architecture.
	oPath = 0x200000

	// the kernel's own symlink limit; a chain accepted here is one the
	// daemon's mount would also accept.
	maxSymlinks = 40
)

var errSourceMissing = errors.New("source does not exist")

type resolveMode int

const (
	resolvePath resolveMode = iota
	resolveExisting
	resolveCreate
)

// resolves a tenant-view path inside the tenant root. Absolute
// link targets restart at the root, ".." is clamped there, every component is
// opened with O_NOFOLLOW and the only absolute path given to the kernel is the
// root itself. resolvePath returns the resulting host path even when the tail
// does not exist. resolveExisting returns errSourceMissing when the path does
// not exist. resolveCreate creates missing directories relative to opened
// parents.
func resolveTenantPath(source string, mode resolveMode) (string, error) {
	rootFD, err := syscall.Open(tenantRoot, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", fmt.Errorf("resolveTenantPath %q: %v", source, err)
	}
	defer syscall.Close(rootFD)

	dirFD := rootFD
	dirOwned := false

	closeDir := func() {
		if dirOwned {
			syscall.Close(dirFD)
			dirFD = rootFD
			dirOwned = false
		}
	}
	defer closeDir()

	var resolved []string

	pending := strings.Split(source, "/")
	links := 0

	for len(pending) > 0 {
		component := pending[0]
		pending = pending[1:]

		switch component {
		case "", ".":
			continue

		case "..":
			if len(resolved) == 0 {
				continue // clamped at the tenant root
			}

			parentFD, err := syscall.Openat(dirFD, "..", oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
			if err != nil {
				return "", fmt.Errorf("resolveTenantPath %q: %v", source, err)
			}

			closeDir()
			dirFD, dirOwned = parentFD, true
			resolved = resolved[:len(resolved)-1]
			continue
		}

		fd, err := syscall.Openat(dirFD, component, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			if err == syscall.ENOENT || (err == syscall.ENOTDIR && mode == resolvePath) {
				if mode == resolvePath {
					// Nothing below here exists, so the remaining components
					// are lexical and cannot involve a link.
					resolved = appendTail(resolved, append([]string{component}, pending...))
					return containPathToPrefix(resolved, source)
				}

				if mode == resolveExisting {
					return "", errSourceMissing
				}

				resolved = appendTail(resolved, append([]string{component}, pending...))
				if err := openOrCreateResolved(rootFD, resolved, source); err != nil {
					return "", err
				}

				return containPathToPrefix(resolved, source)
			}

			return "", fmt.Errorf("resolveTenantPath %q: %v", source, err)
		}

		var stat syscall.Stat_t
		if err := syscall.Fstat(fd, &stat); err != nil {
			syscall.Close(fd)
			return "", fmt.Errorf("resolveTenantPath %q: %v", source, err)
		}

		switch stat.Mode & syscall.S_IFMT {
		case syscall.S_IFLNK:
			syscall.Close(fd)

			links++
			if links > maxSymlinks {
				return "", fmt.Errorf("resolveTenantPath %q: symlink loop", source)
			}

			target, err := readlinkAt(dirFD, component)
			if err != nil {
				return "", fmt.Errorf("resolveTenantPath %q: %v", source, err)
			}

			if strings.HasPrefix(target, "/") {
				// an absolute target starts at the tenant root, never at the
				// bootstrap root.
				closeDir()
				resolved = resolved[:0]
			}

			pending = append(strings.Split(target, "/"), pending...)

		case syscall.S_IFDIR:
			closeDir()
			dirFD, dirOwned = fd, true
			resolved = append(resolved, component)

		default:
			if mode == resolvePath {
				syscall.Close(fd)
				resolved = append(resolved, component)

				if len(pending) > 0 {
					// A non-directory with components left over: ENOTDIR for the
					// daemon, but a dangling path for us.
					resolved = appendTail(resolved, pending)
				}

				return containPathToPrefix(resolved, source)
			}

			if hasPathComponent(pending) {
				syscall.Close(fd)
				return "", fmt.Errorf("resolveTenantPath %q: %v", source, syscall.ENOTDIR)
			}

			syscall.Close(fd)
			resolved = append(resolved, component)
			return containPathToPrefix(resolved, source)
		}
	}

	return containPathToPrefix(resolved, source)
}

// appendTail cleans components that do not exist. A non-existent tail holds no
// link, so dot components are resolved lexically and ".." still clamps at the
// tenant root.
func appendTail(resolved []string, tail []string) []string {
	for _, component := range tail {
		switch component {
		case "", ".":

		case "..":
			if len(resolved) > 0 {
				resolved = resolved[:len(resolved)-1]
			}

		default:
			resolved = append(resolved, component)
		}
	}

	return resolved
}

func hasPathComponent(pending []string) bool {
	for _, component := range pending {
		if component != "" && component != "." {
			return true
		}
	}

	return false
}

// openOrCreateResolved walks resolved from the root, creating missing
// directories with mkdirat relative to opened parents.
func openOrCreateResolved(rootFD int, resolved []string, source string) error {
	current := rootFD
	owned := false

	closeCurrent := func() {
		if owned {
			syscall.Close(current)
		}
	}
	defer closeCurrent()

	for _, component := range resolved {
		fd, err := syscall.Openat(current, component, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err == syscall.ENOENT {
			if err := syscall.Mkdirat(current, component, 0o755); err != nil && err != syscall.EEXIST {
				return fmt.Errorf("openOrCreateResolved %q: %v", source, err)
			}

			fd, err = syscall.Openat(current, component, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		}

		if err != nil {
			return fmt.Errorf("openOrCreateResolved %q: %v", source, err)
		}

		closeCurrent()
		current, owned = fd, true
	}

	return nil
}

// applies the final containment assertion to the resolved components.
// It is unreachable by construction and turns a resolver bug into an error.
func containPathToPrefix(resolvedPathComponents []string, originalPath string) (string, error) {
	result := tenantRoot
	if len(resolvedPathComponents) > 0 {
		result = tenantRoot + "/" + strings.Join(resolvedPathComponents, "/")
	}

	if result != tenantRoot && !strings.HasPrefix(result, tenantRoot+"/") {
		return "", fmt.Errorf("containPathToPrefix logic error: %q escapes %s", originalPath, tenantRoot)
	}

	return result, nil
}

// readlinkAt reads a link target relative to dirFD. The syscall package has no
// exported wrapper; SYS_READLINKAT exists on every Linux architecture.
func readlinkAt(dirFD int, name string) (string, error) {
	namePointer, err := syscall.BytePtrFromString(name)
	if err != nil {
		return "", err
	}

	buffer := make([]byte, 256)
	for {
		n, _, errno := syscall.Syscall6(syscall.SYS_READLINKAT,
			uintptr(dirFD),
			uintptr(unsafe.Pointer(namePointer)),
			uintptr(unsafe.Pointer(&buffer[0])),
			uintptr(len(buffer)), 0, 0)
		if errno != 0 {
			return "", errno
		}

		if int(n) < len(buffer) {
			return string(buffer[:n]), nil
		}

		buffer = make([]byte, len(buffer)*2)
	}
}
