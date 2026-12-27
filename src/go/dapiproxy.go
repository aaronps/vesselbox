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

// Docker API proxy: filters and maps tenant paths to be used on our dind.

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"strconv"
	"strings"
	"time"
)

// tenantRoot is a variable instead of a constant so we can do some "testing"
var tenantRoot = "/tenant"

const (
	listenSocket   = "/run/vesselbox-docker.sock"
	upstreamSocket = "/run/docker.sock"

	socketMode = 0o660
)

type apiMapper struct{}

// turns a tenant path into the path dockerd sees.
func tenantPathToHost(p string) (string, error) {
	// an empty source is an anonymous volume and a bare name is a named
	// volume; neither denotes a path, so neither touches the filesystem.
	if p == "" || isVolumeIdentifier(p) {
		return p, nil
	}

	return resolveTenantPath(p, resolvePath)
}

// isVolumeIdentifier reports whether s is docker's named-volume form: no
// slash, starting alphanumeric. Every other non-absolute source is a path.
func isVolumeIdentifier(s string) bool {
	if s == "" {
		return false
	}

	for i, char := range s {
		switch {
		case char >= 'a' && char <= 'z',
			char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9':

		case i > 0 && (char == '_' || char == '.' || char == '-'):
			// allowed after the first character

		default:
			return false
		}
	}

	return true
}

// turns a path dockerd reports back into the path tenant sees.
func hostPathToTenant(p string) string {
	if tenantPath, ok := maybeExtractTenantPath(p); ok {
		return tenantPath
	}

	if p == tenantRoot {
		return "/"
	}

	if rest, ok := strings.CutPrefix(p, tenantRoot+"/"); ok {
		return "/" + rest
	}

	return p
}

func (m apiMapper) mapHostConfig(hostConfig map[string]any, stageBase string) error {
	if binds, ok := hostConfig["Binds"].([]any); ok {
		for i, entry := range binds {
			value, ok := entry.(string)
			if !ok || value == "" {
				continue
			}

			// [host-src:]container-dest[:options], a lone destination is an
			// anonymous volume.
			parts := strings.Split(value, ":")
			if len(parts) < 2 || parts[0] == "" {
				continue
			}

			mapped, err := tenantPathToStaging(parts[0], stageBase)
			if err != nil {
				return err
			}

			parts[0] = mapped
			binds[i] = strings.Join(parts, ":")
		}
	}

	if mounts, ok := hostConfig["Mounts"].([]any); ok {
		for _, entry := range mounts {
			mount, ok := entry.(map[string]any)
			if !ok {
				continue
			}

			if kind, _ := mount["Type"].(string); kind != "bind" {
				if err := m.remapMountVolumeOptions(mount); err != nil {
					return err
				}

				continue
			}

			mountSource, ok := mount["Source"].(string)
			if !ok {
				continue
			}

			bindOptions, _ := mount["BindOptions"].(map[string]any)
			createMountpoint, _ := bindOptions["CreateMountpoint"].(bool)
			if !createMountpoint {
				if _, err := resolveTenantPath(mountSource, resolveExisting); err != nil {
					if errors.Is(err, errSourceMissing) {
						return fmt.Errorf("bind source path does not exist: %s", mountSource)
					}

					return err
				}
			}

			mapped, err := tenantPathToStaging(mountSource, stageBase)
			if err != nil {
				return err
			}

			mount["Source"] = mapped

			if bindOptions == nil {
				bindOptions = map[string]any{}
				mount["BindOptions"] = bindOptions
			}

			bindOptions["CreateMountpoint"] = true
		}
	}

	if devices, ok := hostConfig["Devices"].([]any); ok {
		for _, entry := range devices {
			device, ok := entry.(map[string]any)
			if !ok {
				continue
			}

			devicePath, ok := device["PathOnHost"].(string)
			if !ok {
				continue
			}

			mapped, err := tenantPathToStaging(devicePath, stageBase)
			if err != nil {
				return err
			}

			device["PathOnHost"] = mapped
		}
	}

	return nil
}

// walks a container object or a list of them and undoes what mapHostConfig does.
func (m apiMapper) unmapResponseDocument(doc any) {
	switch value := doc.(type) {
	case []any:
		for _, entry := range value {
			m.unmapResponseDocument(entry)
		}

	case map[string]any:
		if hostConfig, ok := value["HostConfig"].(map[string]any); ok {
			if binds, ok := hostConfig["Binds"].([]any); ok {
				for i, entry := range binds {
					bind, ok := entry.(string)
					if !ok || bind == "" {
						continue
					}

					parts := strings.Split(bind, ":")
					if len(parts) < 2 || parts[0] == "" {
						continue
					}

					parts[0] = hostPathToTenant(parts[0])
					binds[i] = strings.Join(parts, ":")
				}
			}

			if mounts, ok := hostConfig["Mounts"].([]any); ok {
				m.unmapEntries(mounts, "Source")
			}

			if devices, ok := hostConfig["Devices"].([]any); ok {
				m.unmapEntries(devices, "PathOnHost")
			}
		}

		// resolved summary docker adds to inspect and list responses
		if mounts, ok := value["Mounts"].([]any); ok {
			m.unmapEntries(mounts, "Source")
		}
	}
}

func (m apiMapper) unmapEntries(entries []any, key string) {
	for _, entry := range entries {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}

		value, ok := item[key].(string)
		if !ok {
			continue
		}

		item[key] = hostPathToTenant(value)
	}
}

func (m apiMapper) unmapVolumeDocument(doc any) {
	switch value := doc.(type) {
	case []any:
		for _, entry := range value {
			m.unmapVolumeDocument(entry)
		}

	case map[string]any:
		if volumes, ok := value["Volumes"].([]any); ok {
			m.unmapVolumeDocument(volumes)
		}

		if options, ok := value["Options"].(map[string]any); ok {
			for key, entry := range options {
				if text, ok := entry.(string); ok {
					options[key] = hostPathToTenant(text)
				}
			}
		}
	}
}

// rewrites the mount paths of a container create request into a fresh staging
// tree.
func (m apiMapper) remapContainersCreate(doc map[string]any) error {
	hostConfig, ok := doc["HostConfig"].(map[string]any)
	if !ok {
		return nil
	}

	stageBase, err := newStagingPath()
	if err != nil {
		return err
	}

	return m.mapHostConfig(hostConfig, stageBase)
}

func (m apiMapper) remapVolumesCreate(doc map[string]any) error {
	if driver, ok := doc["Driver"].(string); ok && driver != "" && driver != "local" {
		return errors.New("driver is not allowed")
	}

	opts, ok := doc["DriverOpts"].(map[string]any)
	if !ok {
		return nil
	}

	return m.remapVolumeDriverOpts(opts)
}

func (m apiMapper) remapVolumeDriverOpts(opts map[string]any) error {
	if len(opts) == 0 {
		return nil
	}

	for key := range opts {
		switch key {
		case "type", "device", "o":
		default:
			return fmt.Errorf("option %q is not allowed", key)
		}
	}

	switch kind, _ := opts["type"].(string); kind {
	case "":
		return errors.New("type= is missing")

	case "nfs", "nfs4":
		return nil

	case "tmpfs":
		opts["device"] = "tmpfs"
		return nil

	case "none", "ext4":
		return m.remapVolumeDevice(opts)

	default:
		return fmt.Errorf("type=%s is not allowed", kind)
	}
}

// translates the path in device= into the tenant view.
func (m apiMapper) remapVolumeDevice(opts map[string]any) error {
	devicePath, ok := opts["device"].(string)
	if !ok || !strings.HasPrefix(devicePath, "/") {
		return errors.New("device= is not a path")
	}

	mapped, err := tenantPathToHost(devicePath)
	if err != nil {
		return errors.New("device= is forbidden")
	}

	opts["device"] = mapped
	return nil
}

// handle --mount type=volume entry
func (m apiMapper) remapMountVolumeOptions(mount map[string]any) error {
	if kind, _ := mount["Type"].(string); kind != "volume" {
		return nil
	}

	volumeOptions, ok := mount["VolumeOptions"].(map[string]any)
	if !ok {
		return nil
	}

	driverConfig, ok := volumeOptions["DriverConfig"].(map[string]any)
	if !ok {
		return nil
	}

	if name, ok := driverConfig["Name"].(string); ok && name != "" && name != "local" {
		return errors.New("driver is not allowed")
	}

	volumeDriverOptions, ok := driverConfig["Options"].(map[string]any)
	if !ok {
		return nil
	}

	return m.remapVolumeDriverOpts(volumeDriverOptions)
}

type dockerProxy struct {
	mapper *apiMapper
	proxy  *httputil.ReverseProxy
}

func (p *dockerProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := apiPath(r.URL.Path)

	if strings.HasPrefix(path, "/plugins") {
		http.Error(w, "plugins are not allowed", http.StatusForbidden)
		return
	}

	var newBody []byte
	var err error

	if r.Method == http.MethodPost {
		var doc map[string]any

		switch path {
		case "/containers/create":
			doc, err = readJsonRequest(r)
			if err == nil {
				err = p.mapper.remapContainersCreate(doc)
			}

		case "/volumes/create":
			doc, err = readJsonRequest(r)
			if err == nil {
				err = p.mapper.remapVolumesCreate(doc)
			}
		}

		if err == nil && doc != nil {
			newBody, err = encode(doc)
		}

		if err != nil {
			log.Printf("%s: %v", prog, err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	if newBody != nil {
		r.Body = io.NopCloser(bytes.NewReader(newBody))
		r.ContentLength = int64(len(newBody))
		r.Header.Set("Content-Length", strconv.Itoa(len(newBody)))
	}

	p.proxy.ServeHTTP(w, r)
}

func readJsonRequest(r *http.Request) (map[string]any, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, fmt.Errorf("reading body: %w", err)
	}

	var doc map[string]any
	if err := decodeJson(bytes.TrimSpace(body), &doc); err != nil {
		return nil, fmt.Errorf("reading body: %w", err)
	}

	return doc, nil
}

func (p *dockerProxy) modifyResponse(res *http.Response) error {
	if res.Request == nil {
		return nil
	}

	path := apiPath(res.Request.URL.Path)

	switch {
	case path == "/containers/json" ||
		(strings.HasPrefix(path, "/containers/") &&
			strings.HasSuffix(path, "/json") &&
			strings.Count(path, "/") == 3):

		if res.StatusCode != http.StatusOK {
			return nil
		}

		return remapResponseBody(res, func(doc any) {
			p.mapper.unmapResponseDocument(doc)
		})

	case path == "/volumes" || strings.HasPrefix(path, "/volumes/"):
		// create, inspect and list all return a volume document.
		// prune too, but its document has no options and passes untouched.
		if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
			return nil
		}

		return remapResponseBody(res, func(doc any) {
			p.mapper.unmapVolumeDocument(doc)
		})
	}

	return nil
}

// decodes a JSON response, applies fn and re-encodes it.
func remapResponseBody(res *http.Response, fn func(doc any)) error {
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil || len(body) == 0 {
		return err
	}

	var doc any
	if err := decodeJson(body, &doc); err != nil {
		// not something we understand, hand it over untouched.
		return nil
	}

	fn(doc)

	out, err := encode(doc)
	if err != nil {
		return err
	}

	res.Body = io.NopCloser(bytes.NewReader(out))
	res.ContentLength = int64(len(out))
	res.Header.Set("Content-Length", strconv.Itoa(len(out)))

	return nil
}

func runAPIProxy() {
	listen := envOr("VESSELBOX_DOCKER_SOCK", listenSocket)
	upstream := envOr("VESSELBOX_DOCKER_UPSTREAM", upstreamSocket)

	// the socket may be a leftover from a previous run.
	if err := os.Remove(listen); err != nil && !os.IsNotExist(err) {
		log.Fatalf("%s: %v", prog, err)
	}

	p := &dockerProxy{mapper: &apiMapper{}}

	p.proxy = &httputil.ReverseProxy{
		Director: func(r *http.Request) {
			r.URL.Scheme = "http"
			r.URL.Host = "docker"
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, "unix", upstream)
			},
			MaxIdleConns:    16,
			IdleConnTimeout: 90 * time.Second,
		},
		// streaming endpoints (logs -f, attach, exec) must not be buffered.
		FlushInterval:  -1,
		ModifyResponse: p.modifyResponse,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("%s: %s %s: %v", prog, r.Method, r.URL.Path, err)
			w.WriteHeader(http.StatusBadGateway)
		},
	}

	listener, err := net.Listen("unix", listen)
	if err != nil {
		log.Fatalf("%s: %v", prog, err)
	}

	if err := os.Chmod(listen, socketMode); err != nil {
		log.Fatalf("%s: %v", prog, err)
	}

	log.Printf("%s: %s -> %s, tenant root %s", prog, listen, upstream, tenantRoot)

	go runStagingCleanup(upstream)

	server := &http.Server{
		Handler:           p,
		ReadHeaderTimeout: 30 * time.Second,
	}

	if err := server.Serve(listener); err != nil {
		log.Fatalf("%s: %v", prog, err)
	}
}

// drops the /v1.xx prefix so endpoints can be matched by suffix.
func apiPath(p string) string {
	rest, ok := strings.CutPrefix(p, "/v")
	if !ok {
		return p
	}

	version, tail, ok := strings.Cut(rest, "/")
	if !ok || !isVersion(version) {
		return p
	}

	return "/" + tail
}

func isVersion(s string) bool {
	if s == "" {
		return false
	}

	for _, char := range s {
		if (char < '0' || char > '9') && char != '.' {
			return false
		}
	}

	return true
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}

	return fallback
}

func decodeJson(raw []byte, doc any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	return decoder.Decode(doc)
}
