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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// mountSpec builds a config.json with one bind mount per source.
func mountSpec(sources ...string) string {
	entries := make([]string, 0, len(sources))

	for _, source := range sources {
		entries = append(entries, fmt.Sprintf(`{"destination":"/data","type":"bind","source":%q}`, source))
	}

	return `{"mounts":[` + strings.Join(entries, ",") + `]}`
}

// writeState mirrors runc's state.json, which records the bundle as a label.
func writeState(t *testing.T, root, id, bundle string) {
	t.Helper()

	writeFixture(t, filepath.Join(root, id, "state.json"),
		fmt.Sprintf(`{"id":%q,"init_process_pid":1,"config":{"labels":[%q]}}`, id, "bundle="+bundle))
}

// AC-1, AC-2, AC-5: only the final component of a mount source is inspected,
// and the refusal names the source in the tenant's view.
func TestRefuseSymlinkMounts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VESSELBOX_TENANT", root)

	makeFixtureDir(t, filepath.Join(root, "dir"))
	writeFixture(t, filepath.Join(root, "dir/child"), "x")
	writeFixture(t, filepath.Join(root, "file"), "x")
	makeFixtureLink(t, "../etc", filepath.Join(root, "link"))

	allowed := []struct{ name, source string }{
		{"directory", filepath.Join(root, "dir")},
		{"regular file", filepath.Join(root, "file")},
		{"missing", filepath.Join(root, "gone")},
		{"below a file", filepath.Join(root, "file", "child")},
	}

	for _, test := range allowed {
		spec := filepath.Join(t.TempDir(), "config.json")
		writeFixture(t, spec, mountSpec(test.source))

		if err := refuseSymlinkMounts(spec); err != nil {
			t.Errorf("%s: refused: %v", test.name, err)
		}
	}

	source := filepath.Join(root, "link")
	spec := filepath.Join(t.TempDir(), "config.json")
	content := mountSpec(filepath.Join(root, "dir"), source)
	writeFixture(t, spec, content)

	err := refuseSymlinkMounts(spec)
	if err == nil {
		t.Fatal("a symlink source was accepted")
	}

	if want := `mount source "/link": symlink`; err.Error() != want {
		t.Fatalf("refusal %q, want %q", err, want)
	}

	if strings.Contains(err.Error(), root) {
		t.Fatalf("refusal leaks the bootstrap root: %v", err)
	}

	after, err := os.ReadFile(spec)
	if err != nil || string(after) != content {
		t.Fatalf("the check rewrote the spec: %q, %v", after, err)
	}
}

// AC-5: the tenant root itself is the tenant view "/".
func TestRefuseSymlinkMountsRootSource(t *testing.T) {
	dir := t.TempDir()

	makeFixtureDir(t, filepath.Join(dir, "real"))
	makeFixtureLink(t, "real", filepath.Join(dir, "root"))

	root := filepath.Join(dir, "root")
	t.Setenv("VESSELBOX_TENANT", root)

	spec := filepath.Join(t.TempDir(), "config.json")
	writeFixture(t, spec, mountSpec(root))

	err := refuseSymlinkMounts(spec)
	if err == nil {
		t.Fatal("a symlink root was accepted")
	}

	if want := `mount source "/": symlink`; err.Error() != want {
		t.Fatalf("refusal %q, want %q", err, want)
	}
}

// AC-5: a source outside the tenant root is reported unchanged.
func TestRefuseSymlinkMountsOutsideRoot(t *testing.T) {
	t.Setenv("VESSELBOX_TENANT", t.TempDir())

	outside := filepath.Join(t.TempDir(), "outside")
	makeFixtureLink(t, "../etc", outside)

	spec := filepath.Join(t.TempDir(), "config.json")
	writeFixture(t, spec, mountSpec(outside))

	err := refuseSymlinkMounts(spec)
	if err == nil {
		t.Fatal("a symlink source was accepted")
	}

	if want := fmt.Sprintf("mount source %q: symlink", outside); err.Error() != want {
		t.Fatalf("refusal %q, want %q", err, want)
	}
}

// AC-5: a stat failure reports its cause, not the PathError path.
func TestRefuseSymlinkMountsStatError(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VESSELBOX_TENANT", root)

	long := strings.Repeat("a", 300)
	spec := filepath.Join(t.TempDir(), "config.json")
	writeFixture(t, spec, mountSpec(filepath.Join(root, long)))

	err := refuseSymlinkMounts(spec)
	if err == nil {
		t.Fatal("a failing stat was accepted")
	}

	if strings.Contains(err.Error(), root) {
		t.Fatalf("refusal leaks the bootstrap root: %v", err)
	}

	if want := fmt.Sprintf("mount source %q: %v", "/"+long, syscall.ENAMETOOLONG); err.Error() != want {
		t.Fatalf("refusal %q, want %q", err, want)
	}
}

// AC-1: mounts without a source are not path mounts.
func TestRefuseSymlinkMountsIgnoresSourceless(t *testing.T) {
	spec := filepath.Join(t.TempDir(), "config.json")
	writeFixture(t, spec, `{"mounts":[{"destination":"/t","type":"tmpfs"},{"destination":"/v","type":"bind","source":""}]}`)

	if err := refuseSymlinkMounts(spec); err != nil {
		t.Fatalf("sourceless mounts refused: %v", err)
	}

	writeFixture(t, spec, `{"process":{}}`)

	if err := refuseSymlinkMounts(spec); err != nil {
		t.Fatalf("spec without mounts refused: %v", err)
	}
}

// AC-4: start resolves the bundle from runc's state file.
func TestRefuseStartSymlinkMounts(t *testing.T) {
	previous := os.Args
	defer func() { os.Args = previous }()

	state := t.TempDir()
	tenant := t.TempDir()
	t.Setenv("VESSELBOX_TENANT", tenant)

	makeFixtureDir(t, filepath.Join(tenant, "data"))
	makeFixtureLink(t, "../etc", filepath.Join(tenant, "link"))

	created := filepath.Join(t.TempDir(), "created")
	writeFixture(t, filepath.Join(created, "config.json"), mountSpec(filepath.Join(tenant, "data")))

	swapped := filepath.Join(t.TempDir(), "swapped")
	writeFixture(t, filepath.Join(swapped, "config.json"), mountSpec(filepath.Join(tenant, "link")))

	writeState(t, state, "created", created)
	writeState(t, state, "swapped", swapped)

	for _, root := range [][]string{{"--root=" + state}, {"--root", state}} {
		os.Args = append(append([]string{"runc"}, root...), "--log-format", "json", "start", "created")

		if err := refuseStartSymlinkMounts("created"); err != nil {
			t.Fatalf("%v: created container refused: %v", root, err)
		}
	}

	os.Args = []string{"runc", "--root", state, "start", "swapped"}

	err := refuseStartSymlinkMounts("swapped")
	if err == nil {
		t.Fatal("the swapped source was accepted")
	}

	if want := `mount source "/link": symlink`; err.Error() != want {
		t.Fatalf("refusal %q, want %q", err, want)
	}

	if strings.Contains(err.Error(), tenant) {
		t.Fatalf("refusal leaks the bootstrap root: %v", err)
	}
}

// AC-4: an unreadable state file or a state without a bundle is a refusal.
func TestStartBundleErrors(t *testing.T) {
	previous := os.Args
	defer func() { os.Args = previous }()

	state := t.TempDir()

	writeFixture(t, filepath.Join(state, "nobundle", "state.json"), `{"id":"nobundle","init_process_pid":1,"config":{"labels":["unrelated=1"]}}`)
	writeFixture(t, filepath.Join(state, "garbage", "state.json"), `not json`)

	os.Args = []string{"runc", "--root", state, "start", "nobundle"}

	for _, id := range []string{"nobundle", "garbage", "absent"} {
		if err := refuseStartSymlinkMounts(id); err == nil {
			t.Fatalf("%s: accepted", id)
		}
	}

	if err := refuseStartSymlinkMounts("nobundle"); !strings.Contains(err.Error(), "bundle") {
		t.Fatalf("missing bundle not named: %v", err)
	}

	os.Args = []string{"runc", "start", "nobundle"}

	if got := stateRoot(); got != defaultStateRoot {
		t.Fatalf("state root %q, want %q", got, defaultStateRoot)
	}
}

// AC-4: start takes the container id, not an option value.
func TestFirstArgument(t *testing.T) {
	cases := []struct {
		args  []string
		want  string
		found bool
	}{
		{[]string{"runc", "start", "c1"}, "c1", true},
		{[]string{"runc", "start", "--detach", "c1"}, "c1", true},
		{[]string{"runc", "start", "--no-pivot", "--no-new-keyring", "c1"}, "c1", true},
		{[]string{"runc", "start", "--pid-file", "/run/p", "c1"}, "c1", true},
		{[]string{"runc", "start", "--console-socket=/tmp/s", "c1"}, "c1", true},
		{[]string{"runc", "start", "--detach"}, "", false},
		{[]string{"runc", "start"}, "", false},
	}

	for _, test := range cases {
		got, found := firstArgument(test.args, 2)
		if got != test.want || found != test.found {
			t.Errorf("%v: got %q, %v; want %q, %v", test.args, got, found, test.want, test.found)
		}
	}
}
