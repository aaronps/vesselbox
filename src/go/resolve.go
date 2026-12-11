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
	"log"
	"strings"
	"syscall"
	"unsafe"
)

const (
	refusalLoop    = "PROXY-SYM-LOOP"
	refusalEscape  = "PROXY-ESCAPE"
	refusalResolve = "PROXY-RESOLVE"

	// O_PATH is missing from the syscall package on some architectures; the
	// value is the same on every Linux architecture.
	oPath = 0x200000

	// the kernel's own symlink limit; a chain accepted here is one the
	// daemon's mount would also accept.
	maxSymlinks = 40
)

// refusal is a mount source the proxy does not hand to dockerd.
type refusal struct {
	class  string
	source string
	root   string
	reason string
}

func (r *refusal) Error() string {
	switch r.class {
	case refusalLoop:
		return fmt.Sprintf("mount source %q: symlink loop", r.source)

	case refusalEscape:
		return fmt.Sprintf("mount source %q escapes %s", r.source, r.root)

	default:
		return fmt.Sprintf("mount source %q: %s", r.source, r.reason)
	}
}

// logRefusal records one line for every request the proxy refuses, naming the
// class and the client-supplied source.
func logRefusal(err error) {
	var deny *refusal
	if errors.As(err, &deny) {
		log.Printf("%s: %s: %v", prog, deny.class, err)
		return
	}

	log.Printf("%s: %v", prog, err)
}

// resolveSource maps a tenant-view path to the bootstrap path dockerd must
// mount. The tenant root is "/" for the whole resolution: absolute link
// targets restart there, ".." is clamped there, every component is opened with
// O_NOFOLLOW and the only absolute path given to the kernel is the root
// itself. The result therefore contains no symlink and never leaves the root.
func (m mapper) resolveSource(source string) (string, error) {
	rootFD, err := syscall.Open(m.root, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", &refusal{class: refusalResolve, source: source, root: m.root, reason: err.Error()}
	}
	defer syscall.Close(rootFD)

	dirFD := rootFD
	dirOwned := false

	closeDir := func() {
		if dirOwned {
			syscall.Close(dirFD)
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
				return "", &refusal{class: refusalResolve, source: source, root: m.root, reason: err.Error()}
			}

			closeDir()
			dirFD, dirOwned = parentFD, true
			resolved = resolved[:len(resolved)-1]
			continue
		}

		fd, err := syscall.Openat(dirFD, component, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			if err == syscall.ENOENT || err == syscall.ENOTDIR {
				// Nothing below here exists, so the remaining components are
				// lexical and cannot involve a link.
				resolved = appendTail(resolved, append([]string{component}, pending...))
				return m.contain(resolved, source)
			}

			return "", &refusal{class: refusalResolve, source: source, root: m.root, reason: err.Error()}
		}

		var stat syscall.Stat_t
		if err := syscall.Fstat(fd, &stat); err != nil {
			syscall.Close(fd)
			return "", &refusal{class: refusalResolve, source: source, root: m.root, reason: err.Error()}
		}

		switch stat.Mode & syscall.S_IFMT {
		case syscall.S_IFLNK:
			syscall.Close(fd)

			links++
			if links > maxSymlinks {
				return "", &refusal{class: refusalLoop, source: source, root: m.root}
			}

			target, err := readlinkAt(dirFD, component)
			if err != nil {
				return "", &refusal{class: refusalResolve, source: source, root: m.root, reason: err.Error()}
			}

			if strings.HasPrefix(target, "/") {
				// an absolute target starts at the tenant root, never at the
				// bootstrap root.
				closeDir()
				dirFD = rootFD
				resolved = resolved[:0]
			}

			pending = append(strings.Split(target, "/"), pending...)

		case syscall.S_IFDIR:
			closeDir()
			dirFD, dirOwned = fd, true
			resolved = append(resolved, component)

		default:
			syscall.Close(fd)
			resolved = append(resolved, component)

			if len(pending) > 0 {
				// A non-directory with components left over: ENOTDIR for the
				// daemon, but a dangling path for us.
				resolved = appendTail(resolved, pending)
			}

			return m.contain(resolved, source)
		}
	}

	return m.contain(resolved, source)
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

// contain applies the final containment assertion to the resolved components.
// It is unreachable by construction and turns a resolver bug into a refusal.
func (m mapper) contain(resolved []string, source string) (string, error) {
	result := m.root
	if len(resolved) > 0 {
		result = m.root + "/" + strings.Join(resolved, "/")
	}

	if result != m.root && !strings.HasPrefix(result, m.root+"/") {
		return "", &refusal{class: refusalEscape, source: source, root: m.root}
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
