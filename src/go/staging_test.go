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
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStagedPathNormalization(t *testing.T) {
	base := "/tmp/staging/id1"

	cases := []struct{ source, want string }{
		{"/home/user/mydir", base + "/home/user/mydir"},
		{"/../../etc/shadow", base + "/etc/shadow"},
		{"/a/./b/../c", base + "/a/c"},
		{"/vbspec/link", base + "/vbspec/link"},
		{"/", base},
		{"foo/bar", base + "/foo/bar"},
		{"//var//lib", base + "/var/lib"},
	}

	for _, test := range cases {
		got, err := tenantPathToStaging(test.source, base)
		if err != nil {
			t.Errorf("%q: %v", test.source, err)
			continue
		}

		if got != test.want {
			t.Errorf("%q: got %q, want %q", test.source, got, test.want)
		}
	}

	for _, source := range []string{"", "myvol", "my.vol_1-2"} {
		got, err := tenantPathToStaging(source, base)
		if err != nil || got != source {
			t.Errorf("%q: got %q, %v", source, got, err)
		}
	}
}

func TestCreateUsesFreshStageAndRepliesStripIt(t *testing.T) {
	m := apiMapper{}

	makeDoc := func() map[string]any {
		return map[string]any{
			"HostConfig": map[string]any{
				"Binds": []any{"/etc/hosts:/hosts:ro"},
			},
		}
	}

	firstDoc := makeDoc()
	if err := m.remapContainersCreate(firstDoc); err != nil {
		t.Fatalf("first create: %v", err)
	}

	secondDoc := makeDoc()
	if err := m.remapContainersCreate(secondDoc); err != nil {
		t.Fatalf("second create: %v", err)
	}

	firstBind := firstDoc["HostConfig"].(map[string]any)["Binds"].([]any)[0].(string)
	secondBind := secondDoc["HostConfig"].(map[string]any)["Binds"].([]any)[0].(string)

	firstSource, _, _ := strings.Cut(firstBind, ":")
	secondSource, _, _ := strings.Cut(secondBind, ":")

	first, ok := maybeExtractStagingBase(firstSource)
	if !ok {
		t.Fatalf("first bind is not staged: %v", firstBind)
	}

	second, ok := maybeExtractStagingBase(secondSource)
	if !ok {
		t.Fatalf("second bind is not staged: %v", secondBind)
	}

	if first == second {
		t.Fatalf("creates share staging path %q", first)
	}

	if firstBind != first+"/etc/hosts:/hosts:ro" {
		t.Fatalf("bind = %v", firstBind)
	}

	cases := []struct{ host, tenant string }{
		{first, "/"},
		{first + "/etc/hosts", "/etc/hosts"},
		{first + "/", "/"},
		{"/tenant/etc/hosts", "/etc/hosts"},
		{"/tmp/staging", "/tmp/staging"},
		{"/tmp/stagingother/x", "/tmp/stagingother/x"},
	}

	for _, test := range cases {
		if got := hostPathToTenant(test.host); got != test.tenant {
			t.Errorf("%q: got %q, want %q", test.host, got, test.tenant)
		}
	}
}

func TestRuntimeStagingSource(t *testing.T) {
	cases := []struct {
		source string
		view   string
		staged bool
	}{
		{"/tmp/staging/abc/etc/hosts", "/etc/hosts", true},
		{"/tmp/staging/abc", "/", true},
		{"/tmp/staging/abc/", "/", true},
		{"/tenant/etc/hosts", "", false},
		{"/var/lib/docker/volumes/v", "", false},
	}

	for _, test := range cases {
		view, staged := maybeExtractTenantPath(test.source)
		if staged != test.staged || view != test.view {
			t.Errorf("%q: got %q, %v; want %q, %v", test.source, view, staged, test.view, test.staged)
		}
	}

	base, ok := maybeExtractStagingBase("/tmp/staging/abc/etc/hosts")
	if !ok || base != "/tmp/staging/abc" {
		t.Fatalf("base = %q, %v", base, ok)
	}
}

func TestOpenSourceKeepsResolvedObject(t *testing.T) {
	root := newTenant(t)
	setTenantRoot(t, root)

	cases := []struct {
		source string
		want   string
		isDir  bool
	}{
		{"/vbspec/linkdir/sub/file", root + "/tmp/vbspec/real/sub/file", false},
		{"/bin/program", root + "/bin/program-a", false},
		{"/vbspec/abs-storage", root + "/var/lib/docker", true},
		{"/vbspec/abs-marker", root + "/tmp/vbspec/marker", false},
	}

	for _, test := range cases {
		resolved, err := resolveTenantPath(test.source, resolveCreate)
		if err != nil {
			t.Errorf("%q: %v", test.source, err)
			continue
		}

		if resolved != test.want {
			t.Errorf("%q: got %q, want %q", test.source, resolved, test.want)
		}

		info, err := os.Stat(resolved)
		if err != nil {
			t.Errorf("%q: stat: %v", test.source, err)
			continue
		}

		if info.IsDir() != test.isDir {
			t.Errorf("%q: isDir %v, want %v", test.source, info.IsDir(), test.isDir)
		}
	}

	if _, err := resolveTenantPath("/vbspec/loop", resolveCreate); err == nil || !strings.Contains(err.Error(), "symlink loop") {
		t.Fatalf("loop error = %v", err)
	}
}

func TestOpenSourceCreatesMissingDirectories(t *testing.T) {
	root := newTenant(t)
	setTenantRoot(t, root)

	resolved, err := resolveTenantPath("/new/a/b", resolveCreate)
	if err != nil {
		t.Fatalf("open missing: %v", err)
	}

	if resolved != filepath.Join(root, "new/a/b") {
		t.Fatalf("resolved = %q", resolved)
	}

	info, err := os.Lstat(resolved)
	if err != nil || !info.IsDir() {
		t.Fatalf("missing directory was not created: %v, %v", info, err)
	}

	if _, err := resolveTenantPath("/vbspec/markerfile/child", resolveCreate); err == nil {
		t.Fatal("a path below a file was accepted")
	}
}

func testStagingBase(t *testing.T) string {
	t.Helper()

	base, err := newStagingPath()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		os.RemoveAll(base)
	})

	return base
}

func TestPrepareStagingPlaceholderReplacesWrongType(t *testing.T) {
	base := testStagingBase(t)

	dirPath := filepath.Join(base, "a", "dir")
	if err := prepareStagingPlaceholder(dirPath, true); err != nil {
		t.Fatalf("prepare dir: %v", err)
	}

	info, err := os.Lstat(dirPath)
	if err != nil || !info.IsDir() {
		t.Fatalf("dir placeholder: %v, %v", info, err)
	}

	filePath := filepath.Join(base, "a", "file")
	if err := os.MkdirAll(filePath, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := prepareStagingPlaceholder(filePath, false); err != nil {
		t.Fatalf("prepare file: %v", err)
	}

	info, err = os.Lstat(filePath)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("file placeholder: %v, %v", info, err)
	}

	if err := prepareStagingPlaceholder(filePath, false); err != nil {
		t.Fatalf("prepare existing file: %v", err)
	}
}

func TestCleanupStagingOnceKeepsLiveContainers(t *testing.T) {
	if err := os.MkdirAll(stagingRoot, 0o700); err != nil {
		t.Fatal(err)
	}

	bases := map[string]string{}
	for _, name := range []string{"live", "trash"} {
		base, err := newStagingPath()
		if err != nil {
			t.Fatal(err)
		}

		bases[name] = base
		if err := os.MkdirAll(filepath.Join(base, "data"), 0o755); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			os.RemoveAll(base)
		})
	}

	sockPath := filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}

	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Path == "/containers/json" {
			w.Write([]byte(`[{"Id":"c1"}]`))
			return
		}

		w.Write([]byte(`{"Id":"c1","Mounts":[{"Source":"` + bases["live"] + `/data"}]}`))
	})}
	go server.Serve(listener)
	defer server.Close()

	if err := cleanupStagingOnce(sockPath, 0); err != nil {
		t.Fatalf("cleanup: %v", err)
	}

	if _, err := os.Stat(bases["live"]); err != nil {
		t.Errorf("live was removed: %v", err)
	}

	if _, err := os.Stat(bases["trash"]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("trash survived cleanup: %v", err)
	}
}

func TestBindMountCreateMountpoint(t *testing.T) {
	root := newTenant(t)
	setTenantRoot(t, root)
	m := apiMapper{}

	makeConfig := func(source string, create *bool) map[string]any {
		mount := map[string]any{"Type": "bind", "Source": source, "Target": "/data"}
		if create != nil {
			mount["BindOptions"] = map[string]any{"CreateMountpoint": *create}
		}

		return map[string]any{"Mounts": []any{mount}}
	}

	yes, no := true, false
	for _, source := range []string{"/missing/path", "/vbspec/dangling"} {
		for _, create := range []*bool{nil, &no} {
			config := makeConfig(source, create)
			err := m.mapHostConfig(config, stagingRoot+"/test")
			if err == nil || err.Error() != "bind source path does not exist: "+source {
				t.Errorf("%s create=%v: error %v", source, create, err)
			}
		}

		config := makeConfig(source, &yes)
		if err := m.mapHostConfig(config, stagingRoot+"/test"); err != nil {
			t.Errorf("%s create=true: %v", source, err)
		}
	}

	config := makeConfig("/vbspec/exists", &no)
	if err := m.mapHostConfig(config, stagingRoot+"/test"); err != nil {
		t.Fatalf("existing source refused: %v", err)
	}

	options := config["Mounts"].([]any)[0].(map[string]any)["BindOptions"].(map[string]any)
	if options["CreateMountpoint"] != true {
		t.Fatalf("CreateMountpoint = %v", options["CreateMountpoint"])
	}
}
