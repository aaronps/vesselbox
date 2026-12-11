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

const (
	tenantRoot     = "/tenant"
	listenSocket   = "/run/vesselbox-docker.sock"
	upstreamSocket = "/run/docker.sock"

	socketMode = 0o660
)

type mapper struct {
	root string
}

// turns a tenant path into the path dockerd sees.
func (m mapper) tenantPathToHost(p string) (string, error) {
	// an empty source is an anonymous volume and a bare name is a named
	// volume; neither denotes a path, so neither touches the filesystem.
	if p == "" || isVolumeIdentifier(p) {
		return p, nil
	}

	return m.resolveSource(p)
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
func (m mapper) hostPathToTenant(p string) string {
	if p == m.root {
		return "/"
	}

	if rest, ok := strings.CutPrefix(p, m.root+"/"); ok {
		return "/" + rest
	}

	return p
}

func (m mapper) mapHostConfig(hostConfig map[string]any) error {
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

			mapped, err := m.tenantPathToHost(parts[0])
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
				continue
			}

			source, ok := mount["Source"].(string)
			if !ok {
				continue
			}

			mapped, err := m.tenantPathToHost(source)
			if err != nil {
				return err
			}

			mount["Source"] = mapped
		}
	}

	if devices, ok := hostConfig["Devices"].([]any); ok {
		for _, entry := range devices {
			device, ok := entry.(map[string]any)
			if !ok {
				continue
			}

			source, ok := device["PathOnHost"].(string)
			if !ok {
				continue
			}

			mapped, err := m.tenantPathToHost(source)
			if err != nil {
				return err
			}

			device["PathOnHost"] = mapped
		}
	}

	return nil
}

// walks a container object or a list of them and undoes what mapHostConfig does.
func (m mapper) unmapResponseDocument(doc any) {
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

					parts[0] = m.hostPathToTenant(parts[0])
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

func (m mapper) unmapEntries(entries []any, key string) {
	for _, entry := range entries {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}

		value, ok := item[key].(string)
		if !ok {
			continue
		}

		item[key] = m.hostPathToTenant(value)
	}
}

// prefixes the paths of a container create request.
func (m mapper) remapContainersCreateRequest(body []byte) ([]byte, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return body, nil
	}

	var doc map[string]any
	if err := decodeJson(body, &doc); err != nil {
		return nil, err
	}

	hostConfig, ok := doc["HostConfig"].(map[string]any)
	if !ok {
		return body, nil
	}

	if err := m.mapHostConfig(hostConfig); err != nil {
		return nil, err
	}

	return encode(doc)
}

type dockerProxy struct {
	mapper *mapper
	proxy  *httputil.ReverseProxy
}

func (p *dockerProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && apiPath(r.URL.Path) == "/containers/create" {
		p.handleContainersCreate(w, r)
		return
	}

	p.proxy.ServeHTTP(w, r)
}

func (p *dockerProxy) handleContainersCreate(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "vesselbox-dapiproxy: reading body: "+err.Error(), http.StatusBadRequest)
		return
	}

	rewritten, err := p.mapper.remapContainersCreateRequest(body)
	if err != nil {
		logRefusal(err)
		http.Error(w, "vesselbox-dapiproxy: "+err.Error(), http.StatusBadRequest)
		return
	}

	r.Body = io.NopCloser(bytes.NewReader(rewritten))
	r.ContentLength = int64(len(rewritten))
	r.Header.Set("Content-Length", strconv.Itoa(len(rewritten)))

	p.proxy.ServeHTTP(w, r)
}

func (p *dockerProxy) modifyResponse(res *http.Response) error {
	if res.StatusCode != http.StatusOK || res.Request == nil || !isContainerRead(res.Request) {
		return nil
	}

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

	p.mapper.unmapResponseDocument(doc)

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
	root := envOr("VESSELBOX_TENANT", tenantRoot)
	listen := envOr("VESSELBOX_DOCKER_SOCK", listenSocket)
	upstream := envOr("VESSELBOX_DOCKER_UPSTREAM", upstreamSocket)

	// the socket may be a leftover from a previous run.
	if err := os.Remove(listen); err != nil && !os.IsNotExist(err) {
		log.Fatalf("%s: %v", prog, err)
	}

	p := &dockerProxy{mapper: &mapper{root: strings.TrimSuffix(root, "/")}}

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

	log.Printf("%s: %s -> %s, tenant root %s", prog, listen, upstream, p.mapper.root)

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

func isContainerRead(r *http.Request) bool {
	p := apiPath(r.URL.Path)

	if p == "/containers/json" {
		return true
	}

	return strings.HasPrefix(p, "/containers/") &&
		strings.HasSuffix(p, "/json") &&
		strings.Count(p, "/") == 3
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
