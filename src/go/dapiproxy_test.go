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

package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The local driver accepts three shapes: no options, type=nfs with an NFS
// source, and type=none with a path to bind-mount. Everything else is
// refused; the only path carrier, device= of the none shape, is remapped
// into the tenant view.
func TestRemapVolumeDriverOpts(t *testing.T) {
	root := t.TempDir()

	makeFixtureLink(t, "loop", root+"/loop")

	tests := []struct {
		name    string
		opts    map[string]any
		want    map[string]any
		wantErr string
	}{
		{
			name: "bind style remaps the device",
			opts: map[string]any{"type": "none", "o": "bind", "device": "/proc"},
			want: map[string]any{"type": "none", "o": "bind", "device": root + "/proc"},
		},
		{
			name: "dot dot is clamped at the tenant root",
			opts: map[string]any{"type": "none", "o": "bind", "device": "/../../etc"},
			want: map[string]any{"type": "none", "o": "bind", "device": root + "/etc"},
		},
		{
			name: "root is the tenant root",
			opts: map[string]any{"type": "none", "o": "bind", "device": "/"},
			want: map[string]any{"type": "none", "o": "bind", "device": root},
		},
		{
			name: "nfs passes through untouched",
			opts: map[string]any{"type": "nfs", "device": "host:/export", "o": "addr=1.2.3.4,rw"},
			want: map[string]any{"type": "nfs", "device": "host:/export", "o": "addr=1.2.3.4,rw"},
		},
		{
			name: "nfs4 passes through untouched",
			opts: map[string]any{"type": "nfs4", "device": "host:/export", "o": "vers=4.1"},
			want: map[string]any{"type": "nfs4", "device": "host:/export", "o": "vers=4.1"},
		},
		{
			name: "an empty options map is a plain volume",
			opts: map[string]any{},
			want: map[string]any{},
		},
		{
			name:    "a missing type is refused",
			opts:    map[string]any{"device": "host:/export"},
			wantErr: "type= is missing",
		},
		{
			name: "tmpfs forces the device",
			opts: map[string]any{"type": "tmpfs", "device": "/evil", "o": "size=100m"},
			want: map[string]any{"type": "tmpfs", "device": "tmpfs", "o": "size=100m"},
		},
		{
			name: "ext4 remaps like none",
			opts: map[string]any{"type": "ext4", "device": "/proc"},
			want: map[string]any{"type": "ext4", "device": root + "/proc"},
		},
		{
			name:    "unknown type is refused",
			opts:    map[string]any{"type": "overlay", "device": "overlay", "o": "lowerdir=/usr"},
			wantErr: "type=overlay is not allowed",
		},
		{
			name:    "a device that is not a path is refused",
			opts:    map[string]any{"type": "none", "o": "bind", "device": "tmpfs"},
			wantErr: "device= is not a path",
		},
		{
			name:    "a missing device is not a path",
			opts:    map[string]any{"type": "none", "o": "bind"},
			wantErr: "device= is not a path",
		},
		{
			name:    "unknown options are refused",
			opts:    map[string]any{"type": "none", "o": "bind", "device": "/data", "weird": "1"},
			wantErr: `option "weird" is not allowed`,
		},
		{
			name:    "a symlink loop is forbidden",
			opts:    map[string]any{"type": "none", "o": "bind", "device": "/loop"},
			wantErr: "device= is forbidden",
		},
	}

	for _, test := range tests {
		opts := make(map[string]any, len(test.opts))
		for key, value := range test.opts {
			opts[key] = value
		}

		err := (mapper{root: root}).remapVolumeDriverOpts(opts)

		if test.wantErr != "" {
			if err == nil {
				t.Errorf("%s: accepted, want %q", test.name, test.wantErr)
				continue
			}

			if err.Error() != test.wantErr {
				t.Errorf("%s: error %q, want %q", test.name, err.Error(), test.wantErr)
			}

			continue
		}

		if err != nil {
			t.Errorf("%s: refused: %v", test.name, err)
			continue
		}

		for key, want := range test.want {
			if got := opts[key]; got != want {
				t.Errorf("%s: %s = %v, want %v", test.name, key, got, want)
			}
		}
	}
}

// a refused device keeps the plain text for the tenant and the classified
// refusal for the log.
func TestRemapVolumeDriverOptsErrorCause(t *testing.T) {
	root := t.TempDir()
	makeFixtureLink(t, "loop", root+"/loop")

	err := (mapper{root: root}).remapVolumeDriverOpts(
		map[string]any{"type": "none", "o": "bind", "device": "/loop"})

	if err == nil || err.Error() != "device= is forbidden" {
		t.Fatalf("error %v, want device= is forbidden", err)
	}

	var denial *refusal
	if !errors.As(err, &denial) {
		t.Fatal("the underlying refusal was lost, the log has no class")
	}
}

func TestRemapVolumesCreate(t *testing.T) {
	root := t.TempDir()
	mapper := mapper{root: root}

	var doc map[string]any
	if err := json.Unmarshal([]byte(`{"Name":"data","Driver":"local","DriverOpts":{"type":"none","o":"bind","device":"/proc"}}`), &doc); err != nil {
		t.Fatalf("fixture is not JSON: %v", err)
	}

	if err := mapper.remapVolumesCreate(doc); err != nil {
		t.Fatalf("refused: %v", err)
	}

	if got := doc["DriverOpts"].(map[string]any)["device"]; got != root+"/proc" {
		t.Fatalf("device = %v, want %v", got, root+"/proc")
	}

	var driverDoc map[string]any
	if err := json.Unmarshal([]byte(`{"Name":"data","Driver":"evil","DriverOpts":{}}`), &driverDoc); err != nil {
		t.Fatalf("fixture is not JSON: %v", err)
	}

	if err := mapper.remapVolumesCreate(driverDoc); err == nil || err.Error() != "driver is not allowed" {
		t.Fatalf("error %v, want driver is not allowed", err)
	}

	var plainDoc map[string]any
	if err := json.Unmarshal([]byte(`{"Name":"data"}`), &plainDoc); err != nil {
		t.Fatalf("fixture is not JSON: %v", err)
	}

	if err := mapper.remapVolumesCreate(plainDoc); err != nil {
		t.Fatalf("plain volume refused: %v", err)
	}
}

// the same options travel inside --mount type=volume on container create.
func TestMapHostConfigVolumeMountOptions(t *testing.T) {
	root := t.TempDir()
	mapper := mapper{root: root}

	hostConfig := map[string]any{
		"Mounts": []any{
			map[string]any{
				"Type":   "volume",
				"Source": "data",
				"Target": "/data",
				"VolumeOptions": map[string]any{
					"DriverConfig": map[string]any{
						"Name":    "local",
						"Options": map[string]any{"type": "none", "o": "bind", "device": "/proc"},
					},
				},
			},
		},
	}

	if err := mapper.mapHostConfig(hostConfig); err != nil {
		t.Fatalf("refused: %v", err)
	}

	mounts := hostConfig["Mounts"].([]any)
	options := mounts[0].(map[string]any)["VolumeOptions"].(map[string]any)["DriverConfig"].(map[string]any)["Options"].(map[string]any)

	if got := options["device"]; got != root+"/proc" {
		t.Fatalf("device = %v, want %v", got, root+"/proc")
	}

	hostConfig = map[string]any{
		"Mounts": []any{
			map[string]any{
				"Type":   "volume",
				"Target": "/data",
				"VolumeOptions": map[string]any{
					"DriverConfig": map[string]any{"Name": "evil", "Options": map[string]any{}},
				},
			},
		},
	}

	if err := mapper.mapHostConfig(hostConfig); err == nil || err.Error() != "driver is not allowed" {
		t.Fatalf("error %v, want driver is not allowed", err)
	}
}

func TestUnmapVolumeDocument(t *testing.T) {
	mapper := mapper{root: "/tenant"}

	doc := map[string]any{
		"Name":       "data",
		"Mountpoint": "/var/lib/docker/volumes/data/_data",
		"Options":    map[string]any{"device": "/tenant/proc", "o": "bind"},
	}

	mapper.unmapVolumeDocument(doc)

	options := doc["Options"].(map[string]any)
	if got := options["device"]; got != "/proc" {
		t.Fatalf("device = %v, want /proc", got)
	}

	if got := options["o"]; got != "bind" {
		t.Fatalf("o = %v, want bind", got)
	}

	if got := doc["Mountpoint"]; got != "/var/lib/docker/volumes/data/_data" {
		t.Fatalf("Mountpoint = %v, docker internals must stay", got)
	}

	list := map[string]any{
		"Volumes": []any{
			map[string]any{"Name": "a", "Options": map[string]any{"device": "/tenant/data"}},
		},
	}

	mapper.unmapVolumeDocument(list)

	entry := list["Volumes"].([]any)[0].(map[string]any)
	if got := entry["Options"].(map[string]any)["device"]; got != "/data" {
		t.Fatalf("list device = %v, want /data", got)
	}
}

// ServeHTTP must refuse plugins before anything touches the upstream.
func TestServeHTTPRejectsPlugins(t *testing.T) {
	proxy := &dockerProxy{mapper: &mapper{root: "/tenant"}}

	for _, path := range []string{"/plugins", "/plugins/pull", "/v1.47/plugins/evil/enable"} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, path, nil)

		proxy.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", path, recorder.Code)
		}

		if !strings.Contains(recorder.Body.String(), "plugins are not allowed") {
			t.Errorf("%s: body %q", path, recorder.Body.String())
		}
	}
}
