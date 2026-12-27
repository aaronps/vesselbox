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
	"path/filepath"
	"strings"
	"testing"
)

// AC-4: an unreadable state file or a state without a bundle is an error.
func TestStartBundleErrors(t *testing.T) {
	state := t.TempDir()

	writeFixture(t, filepath.Join(state, "nobundle", "state.json"), `{"id":"nobundle","init_process_pid":1,"config":{"labels":["unrelated=1"]}}`)
	writeFixture(t, filepath.Join(state, "garbage", "state.json"), `not json`)

	for _, id := range []string{"nobundle", "garbage", "absent"} {
		if _, err := findBundlePathForContainerId(state, id); err == nil {
			t.Fatalf("%s: accepted", id)
		}
	}

	if _, err := findBundlePathForContainerId(state, "nobundle"); !strings.Contains(err.Error(), "bundle") {
		t.Fatalf("missing bundle not named: %v", err)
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
