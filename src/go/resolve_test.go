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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func makeFixtureDir(t *testing.T, path string) {
	t.Helper()

	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}

func makeFixtureLink(t *testing.T, target, path string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}

	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("symlink %s -> %s: %v", path, target, err)
	}
}

// newTenant builds a fixture tree that stands in for the tenant volume.
func newTenant(t *testing.T) string {
	t.Helper()

	root := t.TempDir()

	writeFixture(t, filepath.Join(root, "etc/hostname"), "dev\n")
	writeFixture(t, filepath.Join(root, "etc/shadow"), "root:$6$tenant\n")
	writeFixture(t, filepath.Join(root, "bin/program-a"), "TENANT-A")
	makeFixtureLink(t, "program-a", filepath.Join(root, "bin/program"))
	writeFixture(t, filepath.Join(root, "vbspec/exists/MARKER"), "MARKER")
	writeFixture(t, filepath.Join(root, "vbspec/bin/program-a"), "TENANT-A")
	writeFixture(t, filepath.Join(root, "vbspec/markerfile"), "file")
	writeFixture(t, filepath.Join(root, "tmp/vbspec/marker"), "TENANT-MARKER")
	writeFixture(t, filepath.Join(root, "tmp/vbspec/chain-a"), "TENANT-A")
	writeFixture(t, filepath.Join(root, "tmp/vbspec/real/sub/file"), "REAL")
	writeFixture(t, filepath.Join(root, "tenant/vbspec/exists/MARKER"), "MARKER")

	makeFixtureDir(t, filepath.Join(root, "var/lib/docker"))
	makeFixtureDir(t, filepath.Join(root, "lab/a/b"))

	makeFixtureLink(t, "/", filepath.Join(root, "vbspec/abs-root"))
	makeFixtureLink(t, "/var/lib/docker", filepath.Join(root, "vbspec/abs-storage"))
	makeFixtureLink(t, "/tmp/vbspec/marker", filepath.Join(root, "vbspec/abs-marker"))
	makeFixtureLink(t, "/etc/hostname", filepath.Join(root, "vbspec/abs-file"))
	makeFixtureLink(t, "/tmp/vbspec/chain", filepath.Join(root, "vbspec/abschain"))
	makeFixtureLink(t, "/tmp/vbspec/bootonly", filepath.Join(root, "vbspec/dangling"))
	makeFixtureLink(t, "../../../vbspec/abs-storage", filepath.Join(root, "vbspec/back"))
	makeFixtureLink(t, "/tmp/vbspec/real", filepath.Join(root, "vbspec/linkdir"))
	makeFixtureLink(t, "/tenant/vbspec/exists", filepath.Join(root, "vbspec/tenantlink"))
	makeFixtureLink(t, "program-a", filepath.Join(root, "vbspec/bin/program"))
	makeFixtureLink(t, "chain-a", filepath.Join(root, "tmp/vbspec/chain"))

	makeFixtureLink(t, "/vbspec/loop", filepath.Join(root, "vbspec/loop"))
	makeFixtureLink(t, "/vbspec/loop-b", filepath.Join(root, "vbspec/loop-a"))
	makeFixtureLink(t, "/vbspec/loop-a", filepath.Join(root, "vbspec/loop-b"))
	makeFixtureLink(t, "/vbspec/loop-d", filepath.Join(root, "vbspec/loop-c"))
	makeFixtureLink(t, "/vbspec/loop-e", filepath.Join(root, "vbspec/loop-d"))
	makeFixtureLink(t, "/vbspec/loop-c", filepath.Join(root, "vbspec/loop-e"))

	makeFixtureLink(t, "../var/lib/docker", filepath.Join(root, "lab/rel-storage"))
	makeFixtureLink(t, "../../var/lib/docker", filepath.Join(root, "lab/rel-two-up"))
	makeFixtureLink(t, "../../../var/lib/docker", filepath.Join(root, "lab/rel-three-up"))
	makeFixtureLink(t, "../../../etc/shadow", filepath.Join(root, "lab/rel-shadow"))
	makeFixtureLink(t, "../../../../var/lib/docker", filepath.Join(root, "lab/a/b/rel-nested"))
	makeFixtureLink(t, "../var/lib/docker", filepath.Join(root, "rel-root"))

	// a link chain in every component below the fixture root.
	writeFixture(t, filepath.Join(root, "tmp/vbspec/deep3/file"), "DEEP")
	makeFixtureLink(t, "/tmp/vbspec/deep2", filepath.Join(root, "vbspec/deep1"))
	makeFixtureLink(t, "/tmp/vbspec/deep3", filepath.Join(root, "tmp/vbspec/deep2"))

	return root
}

func mapperFor(root string) mapper {
	return mapper{root: root}
}

func refusalClass(t *testing.T, err error) string {
	t.Helper()

	var deny *refusal
	if !errors.As(err, &deny) {
		t.Fatalf("expected a refusal, got %v", err)
	}

	return deny.class
}

func assertContained(t *testing.T, root, got string) {
	t.Helper()

	if got != root && !strings.HasPrefix(got, root+"/") {
		t.Fatalf("%q is not the tenant root or under %q", got, root)
	}
}

// AC-1, AC-2, AC-9, AC-25: absolute sources and links inside the root.
func TestResolveAbsoluteSource(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	cases := []struct{ source, want string }{
		{"/", root},
		{"/var", root + "/var"},
		{"/var/lib/docker", root + "/var/lib/docker"},
		{"/vbspec/abs-root", root},
		{"/vbspec/abs-storage", root + "/var/lib/docker"},
		{"/vbspec/abs-marker", root + "/tmp/vbspec/marker"},
		{"/vbspec/abs-file", root + "/etc/hostname"},
		{"/vbspec/bin/program", root + "/vbspec/bin/program-a"},
		{"/bin/program", root + "/bin/program-a"},
		{"/vbspec/linkdir/sub/file", root + "/tmp/vbspec/real/sub/file"},
		{"/vbspec/tenantlink", root + "/tenant/vbspec/exists"},
		{"/vbspec/deep1/file", root + "/tmp/vbspec/deep3/file"},
		{"/vbspec/exists", root + "/vbspec/exists"},
		{"/etc/hostname", root + "/etc/hostname"},
		{"/var/", root + "/var"},
		{"//var", root + "/var"},
		{"/var//lib", root + "/var/lib"},
		{"/vbspec/exists/", root + "/vbspec/exists"},
	}

	for _, test := range cases {
		got, err := m.tenantPathToHost(test.source)
		if err != nil {
			t.Errorf("%q: %v", test.source, err)
			continue
		}

		if got != test.want {
			t.Errorf("%q: got %q, want %q", test.source, got, test.want)
		}

		assertContained(t, root, got)
	}

	// the bootstrap data root is a different, real path; the tenant's
	// /var/lib/docker is the only answer.
	got, err := m.tenantPathToHost("/vbspec/abs-storage")
	if err != nil || got == "/var/lib/docker" {
		t.Fatalf("abs-storage resolved to %q, err %v", got, err)
	}
}

// AC-3: a bootstrap decoy with the same absolute target must not be consulted.
func TestBootstrapDecoyNotConsulted(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	bootstrap := t.TempDir()
	writeFixture(t, filepath.Join(bootstrap, "chain-b"), "BOOT-B")
	makeFixtureLink(t, "chain-b", filepath.Join(bootstrap, "chain"))

	// the tenant has the same absolute path, with its own chain.
	tenantDecoy := filepath.Join(root, bootstrap)
	writeFixture(t, filepath.Join(tenantDecoy, "chain-a"), "TENANT-A")
	makeFixtureLink(t, "chain-a", filepath.Join(tenantDecoy, "chain"))
	makeFixtureLink(t, bootstrap+"/chain", filepath.Join(root, "vbspec/abschaindecoy"))

	source := "/vbspec/abschaindecoy"
	got, err := m.tenantPathToHost(source)
	if err != nil {
		t.Fatalf("%q: %v", source, err)
	}

	want := tenantDecoy + "/chain-a"
	if got != want {
		t.Fatalf("%q: got %q, want %q", source, got, want)
	}

	if strings.Contains(got, "chain-b") {
		t.Fatalf("%q followed the bootstrap chain: %q", source, got)
	}

	content, err := os.ReadFile(got)
	if err != nil || string(content) != "TENANT-A" {
		t.Fatalf("mounted content: %q, err %v", content, err)
	}
}

// AC-3, AC-4, AC-15: link targets with .. stay in the tenant and clamp there.
func TestResolveLinkTargetsInRoot(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	cases := []struct{ source, want string }{
		{"/lab/rel-storage", root + "/var/lib/docker"},
		{"/lab/rel-two-up", root + "/var/lib/docker"},
		{"/lab/rel-three-up", root + "/var/lib/docker"},
		{"/lab/a/b/rel-nested", root + "/var/lib/docker"},
		{"/lab/rel-shadow", root + "/etc/shadow"},
		{"/rel-root", root + "/var/lib/docker"},
		{"/vbspec/back", root + "/var/lib/docker"},
	}

	for _, test := range cases {
		got, err := m.tenantPathToHost(test.source)
		if err != nil {
			t.Errorf("%q: %v", test.source, err)
			continue
		}

		if got != test.want {
			t.Errorf("%q: got %q, want %q", test.source, got, test.want)
		}

		assertContained(t, root, got)
	}
}

// AC-5: intermediate components and a literal "/tenant" inside the tenant.
func TestResolveIntermediateLinkAndTenantLiteral(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	got, err := m.tenantPathToHost("/vbspec/linkdir/sub/file")
	if err != nil || got != root+"/tmp/vbspec/real/sub/file" {
		t.Fatalf("intermediate link: %q, %v", got, err)
	}

	got, err = m.tenantPathToHost("/vbspec/tenantlink")
	if err != nil || got != root+"/tenant/vbspec/exists" {
		t.Fatalf("tenant literal: %q, %v", got, err)
	}

	if strings.HasPrefix(got, root+"/tenant/tenant") {
		t.Fatalf("/tenant was treated as the tenant root: %q", got)
	}
}

// AC-6: dangling and ENOTDIR sources are accepted and nothing is created.
func TestResolveDanglingCreatesNothing(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	before := snapshotTree(t, root)

	cases := []struct{ source, want string }{
		{"/vbspec/dangling", root + "/tmp/vbspec/bootonly"},
		{"/lab/does-not-exist", root + "/lab/does-not-exist"},
		{"/vbspec/markerfile/child", root + "/vbspec/markerfile/child"},
		{"/vbspec/markerfile/../exists", root + "/vbspec/exists"},
		{"foo/bar", root + "/foo/bar"},
	}

	for _, test := range cases {
		got, err := m.tenantPathToHost(test.source)
		if err != nil {
			t.Errorf("%q: %v", test.source, err)
			continue
		}

		if got != test.want {
			t.Errorf("%q: got %q, want %q", test.source, got, test.want)
		}

		assertContained(t, root, got)
	}

	after := snapshotTree(t, root)
	if before != after {
		t.Fatalf("the resolver changed the fixture tree\nbefore:\n%s\nafter:\n%s", before, after)
	}

	for _, created := range []string{"/tmp/vbspec/bootonly", "/lab/does-not-exist", "/foo/bar"} {
		if _, err := os.Lstat(root + created); !os.IsNotExist(err) {
			t.Fatalf("%s was created, err %v", created, err)
		}
	}
}

// AC-7: every link cycle is a deterministic PROXY-SYM-LOOP naming the source.
func TestRefuseSymlinkLoops(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	for _, source := range []string{"/vbspec/loop", "/vbspec/loop-a", "/vbspec/loop-c"} {
		first := ""
		for attempt := 0; attempt < 2; attempt++ {
			got, err := m.tenantPathToHost(source)
			if err == nil {
				t.Fatalf("%q: expected a refusal, got %q", source, got)
			}

			if got != "" {
				t.Fatalf("%q: refusal returned a path %q", source, got)
			}

			if class := refusalClass(t, err); class != refusalLoop {
				t.Fatalf("%q: class %q, want %q", source, class, refusalLoop)
			}

			want := fmt.Sprintf("mount source %q: symlink loop", source)
			if err.Error() != want {
				t.Fatalf("%q: message %q, want %q", source, err, want)
			}

			if first != "" && first != err.Error() {
				t.Fatalf("%q: non-deterministic message %q vs %q", source, first, err)
			}

			first = err.Error()
		}
	}
}

// AC-8a, T26, T27: volume identifiers never touch the filesystem.
func TestVolumeIdentifierPassThrough(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gone")
	m := mapperFor(root)

	for _, source := range []string{"", "myvol", "MyVol", "my.vol_1-2", "0abc"} {
		got, err := m.tenantPathToHost(source)
		if err != nil || got != source {
			t.Fatalf("%q: got %q, %v; want it unchanged", source, got, err)
		}
	}

	hostConfig := map[string]any{
		"Binds": []any{"myvol:/d", "/d", "0abc:/x"},
		"Mounts": []any{
			map[string]any{"Type": "volume", "Source": "myvol", "Target": "/v"},
			map[string]any{"Type": "tmpfs", "Target": "/t"},
		},
	}

	if err := m.mapHostConfig(hostConfig); err != nil {
		t.Fatalf("volume identifiers were resolved: %v", err)
	}

	if got := hostConfig["Binds"].([]any)[0]; got != "myvol:/d" {
		t.Fatalf("named volume bind changed: %v", got)
	}

	if got := hostConfig["Mounts"].([]any)[0].(map[string]any)["Source"]; got != "myvol" {
		t.Fatalf("named volume mount changed: %v", got)
	}

	// every other non-absolute form is a path and needs a resolvable root.
	for _, source := range []string{".", "..", ".hidden", "-bad", "foo/bar", "with space"} {
		got, err := m.tenantPathToHost(source)
		if err == nil || got != "" {
			t.Fatalf("%q: got %q, %v; want a refusal", source, got, err)
		}

		if class := refusalClass(t, err); class != refusalResolve {
			t.Fatalf("%q: class %q, want %q", source, class, refusalResolve)
		}
	}
}

// AC-8b, T30, T33, T35: path-like relative sources resolve against the root.
func TestPathLikeRelativeSources(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	cases := []struct{ source, want string }{
		{"foo/bar", root + "/foo/bar"},
		{"./vbspec/exists", root + "/vbspec/exists"},
		{".", root},
		{"./", root},
		{"..", root},
		{"../foo", root + "/foo"},
		{"foo/../bar", root + "/bar"},
		{"a/b/../../../x", root + "/x"},
		{"vbspec/exists", root + "/vbspec/exists"},
	}

	for _, test := range cases {
		got, err := m.tenantPathToHost(test.source)
		if err != nil {
			t.Errorf("%q: %v", test.source, err)
			continue
		}

		if got != test.want {
			t.Errorf("%q: got %q, want %q", test.source, got, test.want)
		}

		assertContained(t, root, got)

		if test.source != "" && !strings.HasPrefix(got, "/") {
			t.Errorf("%q was forwarded as a relative path %q", test.source, got)
		}
	}
}

// AC-9, T31, T21, T22, T29: -v and --mount are identical, options preserved.
func TestBindsMountsDevicesParity(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	hostConfig := map[string]any{
		"Binds": []any{
			"/vbspec/bin/program:/d:ro",
			"/vbspec/abs-storage:/data:rw,z",
			"myvol:/v",
			"/anon",
		},
		"Mounts": []any{
			map[string]any{"Type": "bind", "Source": "/vbspec/bin/program", "Target": "/d", "ReadOnly": true},
			map[string]any{"Type": "bind", "Source": "/vbspec/abs-storage", "Target": "/data"},
			map[string]any{"Type": "volume", "Source": "myvol", "Target": "/v"},
			map[string]any{"Type": "tmpfs", "Target": "/t"},
		},
		"Devices": []any{
			map[string]any{"PathOnHost": "/vbspec/abs-file", "PathInContainer": "/dev/x", "CgroupPermissions": "rwm"},
		},
	}

	if err := m.mapHostConfig(hostConfig); err != nil {
		t.Fatalf("mapHostConfig: %v", err)
	}

	binds := hostConfig["Binds"].([]any)
	mounts := hostConfig["Mounts"].([]any)

	wantChain := root + "/vbspec/bin/program-a"
	wantStorage := root + "/var/lib/docker"

	if got := binds[0]; got != wantChain+":/d:ro" {
		t.Fatalf("bind 0: %v", got)
	}

	if got := binds[1]; got != wantStorage+":/data:rw,z" {
		t.Fatalf("bind 1: %v", got)
	}

	if got := binds[2]; got != "myvol:/v" {
		t.Fatalf("named volume bind changed: %v", got)
	}

	if got := binds[3]; got != "/anon" {
		t.Fatalf("anonymous bind changed: %v", got)
	}

	if got := mounts[0].(map[string]any)["Source"]; got != wantChain {
		t.Fatalf("mount 0: %v", got)
	}

	if got := mounts[1].(map[string]any)["Source"]; got != wantStorage {
		t.Fatalf("mount 1: %v", got)
	}

	if got := mounts[2].(map[string]any)["Source"]; got != "myvol" {
		t.Fatalf("volume mount changed: %v", got)
	}

	if _, ok := mounts[3].(map[string]any)["Source"]; ok {
		t.Fatalf("tmpfs mount gained a source: %v", mounts[3])
	}

	if got := hostConfig["Devices"].([]any)[0].(map[string]any)["PathOnHost"]; got != root+"/etc/hostname" {
		t.Fatalf("device path: %v", got)
	}

	// both mount forms see the same resolved source.
	if mounts[0].(map[string]any)["Source"] != strings.Split(binds[0].(string), ":")[0] {
		t.Fatalf("-v and --mount disagree: %v vs %v", binds[0], mounts[0])
	}
}

// AC-10, T28, T34: client .. components clamp at the root and are never refused.
func TestClientDotComponentsClamped(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	cases := []struct{ source, want string }{
		{"/lab/../var/lib/docker", root + "/var/lib/docker"},
		{"/../../etc/shadow", root + "/etc/shadow"},
		{"../foo", root + "/foo"},
		{"a/b/../../../x", root + "/x"},
		{"/..", root},
		{"/../../../..", root},
		{strings.Repeat("../", 100) + "etc/shadow", root + "/etc/shadow"},
	}

	for _, test := range cases {
		got, err := m.tenantPathToHost(test.source)
		if err != nil {
			t.Errorf("%q: refused: %v", test.source, err)
			continue
		}

		if got != test.want {
			t.Errorf("%q: got %q, want %q", test.source, got, test.want)
		}

		assertContained(t, root, got)
	}
}

// AC-11: hostile sources never produce an out-of-root path or a silent failure.
func TestHostileSourcesStayContained(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	sources := []string{
		"/", "//", "///", "/.", "/./././", "/..", "/../..", "/../../..",
		"/vbspec/abs-root", "/vbspec/abs-root/..", "/vbspec/abs-root/../../..",
		"/vbspec/abs-storage/..", "/vbspec/abs-storage/../..",
		"/vbspec/dangling", "/vbspec/dangling/..", "/vbspec/dangling/../../..",
		"/vbspec/back", "/vbspec/back/..", "/vbspec/linkdir/../../..",
		"/rel-root", "/rel-root/..", "/rel-root/../../../etc/shadow",
		"/vbspec/loop", "/vbspec/loop-a", "/vbspec/loop-c",
		"/vbspec/markerfile/child", "/vbspec/markerfile/../../etc/shadow",
		"foo/bar", "foo/../../../etc/shadow", "../foo", ".", "..",
		strings.Repeat("a/", 200) + "..", "/" + strings.Repeat("a/", 200) + "..",
		"/vbspec/" + strings.Repeat("long-name-", 40),
		"/vbspec/\x00nul",
	}

	for _, source := range sources {
		got, err := m.tenantPathToHost(source)
		if err != nil {
			class := refusalClass(t, err)
			switch class {
			case refusalLoop, refusalEscape, refusalResolve:
			default:
				t.Errorf("%q: unknown refusal class %q", source, class)
			}

			if !strings.Contains(err.Error(), strings.ReplaceAll(source, "\x00", "\\x00")) {
				t.Errorf("%q: message does not name the source: %v", source, err)
			}

			continue
		}

		assertContained(t, root, got)
	}
}

// AC-12: a root that cannot be opened is a PROXY-RESOLVE refusal, not a path.
func TestFailClosedOnUnresolvableRoot(t *testing.T) {
	parent := t.TempDir()

	gone := filepath.Join(parent, "gone")
	makeFixtureDir(t, gone)

	if err := os.Remove(gone); err != nil {
		t.Fatalf("remove fixture root: %v", err)
	}

	rootFile := filepath.Join(parent, "not-a-dir")
	writeFixture(t, rootFile, "x")

	for _, root := range []string{gone, rootFile} {
		m := mapperFor(root)

		for _, source := range []string{"/etc/hostname", "foo/bar", "..", "./x"} {
			got, err := m.tenantPathToHost(source)
			if err == nil || got != "" {
				t.Fatalf("%s %q: got %q, %v; want a refusal", root, source, got, err)
			}

			if class := refusalClass(t, err); class != refusalResolve {
				t.Fatalf("%s %q: class %q, want %q", root, source, class, refusalResolve)
			}

			if !strings.Contains(err.Error(), fmt.Sprintf("%q", source)) {
				t.Fatalf("%s %q: refusal does not name the source: %v", root, source, err)
			}
		}
	}
}

// FR-16: the create request keeps everything but the mapped source fields.
func TestRemapContainersCreate(t *testing.T) {
	root := newTenant(t)
	m := mapperFor(root)

	var doc map[string]any
	if err := json.Unmarshal([]byte(`{"Image":"debian:13","Env":["A=B"],"HostConfig":{"Binds":["/vbspec/exists:/d:ro"],"Mounts":[{"Type":"bind","Source":"/vbspec/abs-file","Target":"/f"}],"Devices":[{"PathOnHost":"/vbspec/abs-file","PathInContainer":"/dev/x"}]}}`), &doc); err != nil {
		t.Fatalf("fixture is not JSON: %v", err)
	}

	if err := m.remapContainersCreate(doc); err != nil {
		t.Fatalf("remapContainersCreate: %v", err)
	}

	if doc["Image"] != "debian:13" {
		t.Fatalf("Image changed: %v", doc["Image"])
	}

	if fmt.Sprint(doc["Env"]) != fmt.Sprint([]any{"A=B"}) {
		t.Fatalf("Env changed: %v", doc["Env"])
	}

	hostConfig := doc["HostConfig"].(map[string]any)
	if got := hostConfig["Binds"].([]any)[0]; got != root+"/vbspec/exists:/d:ro" {
		t.Fatalf("Bind: %v", got)
	}

	if got := hostConfig["Mounts"].([]any)[0].(map[string]any)["Source"]; got != root+"/etc/hostname" {
		t.Fatalf("Mount: %v", got)
	}

	if got := hostConfig["Devices"].([]any)[0].(map[string]any)["PathOnHost"]; got != root+"/etc/hostname" {
		t.Fatalf("Device: %v", got)
	}

	out, err := encode(doc)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	if bytes.Contains(out, []byte(`"/vbspec/`)) || bytes.Contains(out, []byte(`"/tenant`)) {
		t.Fatalf("result still contains a tenant-view or tenant-rooted source: %s", out)
	}

	var loopDoc map[string]any
	if err := json.Unmarshal([]byte(`{"HostConfig":{"Binds":["/vbspec/loop:/d"]}}`), &loopDoc); err != nil {
		t.Fatalf("fixture is not JSON: %v", err)
	}

	if err := m.remapContainersCreate(loopDoc); err == nil {
		t.Fatal("loop request: want a refusal")
	} else if class := refusalClass(t, err); class != refusalLoop {
		t.Fatalf("loop request: class %q", class)
	}
}

// FR-9: the reply mapping is unchanged; it is a pure prefix strip.
func TestReplyMappingUnchanged(t *testing.T) {
	m := mapperFor("/tenant")

	cases := []struct{ host, tenant string }{
		{"/tenant", "/"},
		{"/tenant/var", "/var"},
		{"/tenant/var/", "/var/"},
		{"/tenant/tmp/vbspec/chain-a", "/tmp/vbspec/chain-a"},
		{"/var/lib/docker", "/var/lib/docker"},
		{"/tenantfoo", "/tenantfoo"},
	}

	for _, test := range cases {
		if got := m.hostPathToTenant(test.host); got != test.tenant {
			t.Errorf("%q: got %q, want %q", test.host, got, test.tenant)
		}
	}
}

// FR-12, NFR-7: every refusal is one log line with class and source.
func TestRefusalLogging(t *testing.T) {
	var captured bytes.Buffer

	previous := log.Writer()
	log.SetOutput(&captured)
	defer log.SetOutput(previous)

	logRefusal(&refusal{class: refusalLoop, source: "/vbspec/loop", root: "/tenant"})

	line := captured.String()
	if !strings.Contains(line, refusalLoop) || !strings.Contains(line, "/vbspec/loop") {
		t.Fatalf("log line: %q", line)
	}

	if strings.Count(strings.TrimSuffix(line, "\n"), "\n") != 0 {
		t.Fatalf("refusal logged more than one line: %q", line)
	}
}

// snapshotTree records names, modes, sizes, link targets and file contents.
func snapshotTree(t *testing.T, root string) string {
	t.Helper()

	var builder strings.Builder

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		fmt.Fprintf(&builder, "%s %v %d", rel, info.Mode(), info.Size())

		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}

			fmt.Fprintf(&builder, " -> %s", target)
		} else if info.Mode().IsRegular() {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}

			fmt.Fprintf(&builder, " %q", content)
		}

		builder.WriteByte('\n')

		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}

	return builder.String()
}
