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

// Staging cleanup: event-driven wakeups plus periodic reconciliation against
// the containers Docker still knows about.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	stagingSweepInterval = time.Minute
	stagingMinimumAge    = time.Minute
)

func runStagingCleanup(upstream string) {
	ticker := time.NewTicker(stagingSweepInterval)
	defer ticker.Stop()

	for range ticker.C {
		if err := cleanupStagingOnce(upstream, stagingMinimumAge); err != nil {
			log.Printf("%s: staging cleanup: %v", prog, err)
		}
	}
}

func cleanupStagingOnce(upstream string, minAge time.Duration) error {
	entries, err := os.ReadDir(stagingRoot)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return err
	}

	candidates := map[string]time.Time{}

	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}

		candidates[filepath.Join(stagingRoot, entry.Name())] = info.ModTime()
	}

	if len(candidates) == 0 {
		return nil
	}

	containersDocument, err := dockerGetUnix(upstream, "/containers/json?all=1")
	if err != nil {
		return err
	}

	if containers, ok := containersDocument.([]any); ok {
		for _, entry := range containers {
			container, _ := entry.(map[string]any)
			id, _ := container["Id"].(string)
			if id == "" {
				continue
			}

			base, found := findStagingBase(container)
			if !found {
				inspectDocument, err := dockerGetUnix(upstream, "/containers/"+url.PathEscape(id)+"/json")
				if err != nil {
					return err
				}

				inspect, _ := inspectDocument.(map[string]any)
				base, found = findStagingBase(inspect)
			}

			if !found {
				continue
			}

			if _, ok := candidates[base]; !ok {
				log.Printf("%s: staging cleanup: container %s references staging base %s not in candidates", prog, id, base)
				continue
			}

			delete(candidates, base)
			if len(candidates) == 0 {
				return nil
			}
		}
	}

	for base, modTime := range candidates {
		if minAge > 0 && time.Since(modTime) < minAge {
			continue
		}

		if err := cleanupStagingBase(base); err != nil {
			log.Printf("%s: staging cleanup %s: %v", prog, base, err)
		}
	}

	return nil
}

func findStagingBase(container map[string]any) (string, bool) {
	if mounts, ok := container["Mounts"].([]any); ok {
		if base, ok := findStagingBaseInMounts(mounts); ok {
			return base, true
		}
	}

	hostConfig, _ := container["HostConfig"].(map[string]any)
	if hostConfig == nil {
		return "", false
	}

	if mounts, ok := hostConfig["Mounts"].([]any); ok {
		if base, ok := findStagingBaseInMounts(mounts); ok {
			return base, true
		}
	}

	if binds, ok := hostConfig["Binds"].([]any); ok {
		for _, entry := range binds {
			bind, _ := entry.(string)
			source, _, _ := strings.Cut(bind, ":")

			if base, ok := maybeExtractStagingBase(source); ok {
				return base, true
			}
		}
	}

	if devices, ok := hostConfig["Devices"].([]any); ok {
		for _, entry := range devices {
			device, _ := entry.(map[string]any)
			pathOnHost, _ := device["PathOnHost"].(string)

			if base, ok := maybeExtractStagingBase(pathOnHost); ok {
				return base, true
			}
		}
	}

	return "", false
}

func findStagingBaseInMounts(mounts []any) (string, bool) {
	for _, entry := range mounts {
		mount, _ := entry.(map[string]any)
		source, _ := mount["Source"].(string)

		if base, ok := maybeExtractStagingBase(source); ok {
			return base, true
		}
	}

	return "", false
}

func cleanupStagingBase(base string) error {
	if filepath.Dir(base) != stagingRoot {
		return errors.New("staging path is not a direct child of the staging root")
	}

	if err := unmountUnder(base, true); err != nil {
		return err
	}

	if err := os.RemoveAll(base); err != nil {
		return err
	}

	log.Printf("%s: staging cleanup removed %s", prog, base)

	return nil
}

func unmountUnder(base string, includeBase bool) error {
	mounts, err := mountPointsUnder(base)
	if err != nil {
		return err
	}

	var firstErr error

	for _, mountPoint := range mounts {
		if !includeBase && mountPoint == base {
			continue
		}

		if err := syscall.Unmount(mountPoint, syscall.MNT_DETACH); err != nil {
			if err == syscall.EINVAL || err == syscall.ENOENT {
				continue
			}

			if firstErr == nil {
				firstErr = err
			}
		}
	}

	return firstErr
}

func mountPointsUnder(base string) ([]string, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}

	var mounts []string

	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}

		mountPoint := unescapeMountInfo(fields[4])
		if mountPoint == base || strings.HasPrefix(mountPoint, base+"/") {
			mounts = append(mounts, mountPoint)
		}
	}

	sort.Slice(mounts, func(i, j int) bool {
		return len(mounts[i]) > len(mounts[j])
	})

	return mounts, nil
}

func unescapeMountInfo(text string) string {
	var out strings.Builder

	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+3 < len(text) &&
			isOctal(text[i+1]) && isOctal(text[i+2]) && isOctal(text[i+3]) {
			value := (text[i+1]-'0')*64 + (text[i+2]-'0')*8 + (text[i+3] - '0')
			out.WriteByte(value)
			i += 3
			continue
		}

		out.WriteByte(text[i])
	}

	return out.String()
}

func isOctal(char byte) bool {
	return char >= '0' && char <= '7'
}

func isMountPoint(path string) bool {
	mounts, err := mountPointsUnder(path)
	if err != nil {
		return false
	}

	for _, point := range mounts {
		if point == path {
			return true
		}
	}

	return false
}

func dockerUnixClient(upstream string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, "unix", upstream)
			},
		},
	}
}

func dockerGetUnix(upstream, path string) (any, error) {
	client := dockerUnixClient(upstream)
	client.Timeout = 30 * time.Second

	response, err := client.Get("http://docker" + path)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, errors.New("docker returned " + response.Status)
	}

	var document any
	if err := json.NewDecoder(response.Body).Decode(&document); err != nil {
		return nil, err
	}

	return document, nil
}
