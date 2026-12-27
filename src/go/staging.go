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

// Staging path handling.

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const stagingRoot = "/tmp/staging"

func newStagingPath() (string, error) {
	var raw [12]byte

	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}

	return stagingRoot + "/" + hex.EncodeToString(raw[:]), nil
}

// removes . and .. lexically, clamping at the tenant root.
func normalizeTenantPath(path string) ([]string, error) {
	var parts []string

	for _, component := range strings.Split(path, "/") {
		switch component {
		case "", ".":

		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}

		default:
			parts = append(parts, component)
		}
	}

	return parts, nil
}

func tenantPathToStaging(path, stageBase string) (string, error) {
	if path == "" || isVolumeIdentifier(path) {
		return path, nil
	}

	parts, err := normalizeTenantPath(path)
	if err != nil {
		return "", err
	}

	if len(parts) == 0 {
		return stageBase, nil
	}

	return stageBase + "/" + strings.Join(parts, "/"), nil
}

func maybeExtractTenantPath(maybeStagingPath string) (string, bool) {
	rest, ok := strings.CutPrefix(maybeStagingPath, stagingRoot+"/")
	if !ok {
		return "", false
	}

	idx := strings.IndexByte(rest, '/')
	if idx == -1 {
		return "/", true
	}

	return rest[idx:], true
}

func maybeExtractStagingBase(maybeStagingPath string) (string, bool) {
	rest, ok := strings.CutPrefix(maybeStagingPath, stagingRoot+"/")
	if !ok {
		return "", false
	}

	idx := strings.IndexByte(rest, '/')
	if idx == 0 {
		return "", false
	} else if idx == -1 {
		return stagingRoot + "/" + rest, true
	}

	return stagingRoot + "/" + rest[:idx], true
}

func prepareStagingMounts(spec map[string]any, skipMounted bool) error {
	mounts, _ := spec["mounts"].([]any)

	for _, entry := range mounts {
		mount, _ := entry.(map[string]any)

		mountSource, _ := mount["source"].(string)
		if mountSource == "" {
			continue
		}

		tenantPath, staged := maybeExtractTenantPath(mountSource)

		if !staged {
			continue
		}

		if skipMounted && isMountPoint(mountSource) {
			continue
		}

		if err := prepareStagingMount(mountSource, tenantPath); err != nil {
			return err
		}
	}

	return nil
}

func prepareStagingMount(mountSource, tenantPath string) error {
	resolvedTenantPath, err := resolveTenantPath(tenantPath, resolveCreate)
	if err != nil {
		return err
	}

	root, err := os.OpenRoot(tenantRoot)
	if err != nil {
		return err
	}
	defer root.Close()

	relativeTenantPath, err := filepath.Rel(tenantRoot, resolvedTenantPath)
	if err != nil {
		return err
	}

	file, err := root.OpenFile(relativeTenantPath, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return mountRefusal(tenantPath, err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return err
	}

	if err := prepareStagingPlaceholder(mountSource, info.IsDir()); err != nil {
		return err
	}

	flags := uintptr(syscall.MS_BIND)
	if info.IsDir() {
		flags |= syscall.MS_REC
	}

	sourceFD := fmt.Sprintf("/proc/self/fd/%d", file.Fd())
	if err := syscall.Mount(sourceFD, mountSource, "", flags, ""); err != nil {
		return mountRefusal(tenantPath, err)
	}

	return nil
}

func prepareStagingPlaceholder(mountSource string, wantDir bool) error {
	if err := os.MkdirAll(filepath.Dir(mountSource), 0o755); err != nil {
		return err
	}

	if isMountPoint(mountSource) {
		if err := syscall.Unmount(mountSource, syscall.MNT_DETACH); err != nil && err != syscall.EINVAL {
			return err
		}
	}

	info, err := os.Lstat(mountSource)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err == nil {
		compatible := info.IsDir()
		if !wantDir {
			compatible = info.Mode().IsRegular()
		}

		if !compatible {
			if err := os.RemoveAll(mountSource); err != nil {
				return err
			}

			err = fs.ErrNotExist
		}
	}

	if errors.Is(err, fs.ErrNotExist) {
		if wantDir {
			return os.Mkdir(mountSource, 0o755)
		}

		file, err := os.Create(mountSource)
		if err != nil {
			return err
		}

		return file.Close()
	}

	// when the target is "compatible" err is nil
	return err
}

func mountRefusal(tenantSource string, err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}

	return fmt.Errorf("mount source %q: %v", tenantSource, err)
}
