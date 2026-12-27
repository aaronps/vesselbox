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

// Transparent wrapper around runc: modifies the OCI spec before running runc.

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	runcPath = "/usr/bin/runc.real"

	// pid namespace handle kept by vesselbox-init (TENANT_NS_PID_FD)
	tenantPIDNamespace = "/proc/1/fd/101"

	capSysPtrace = 19

	// runc's state root when --root is not given
	defaultStateRoot = "/run/runc"
)

// capability sets handed to containers.
var tenantCapabilities = []string{
	"CAP_CHOWN",
	"CAP_DAC_OVERRIDE",
	"CAP_FOWNER",
	"CAP_FSETID",
	"CAP_KILL",
	"CAP_SETGID",
	"CAP_SETUID",
	"CAP_SETPCAP",
	"CAP_NET_BIND_SERVICE",
	"CAP_NET_RAW",
	"CAP_SYS_CHROOT",
	"CAP_AUDIT_WRITE",
	"CAP_SETFCAP",
}

// Because we are scanning the runc options ourselfes to find the `command` and
// the container id, we need to keep a list of which options consumes the next
// argument.
// IMPORTANT: this may break if options are modified upstream.
var valueOptions = []string{
	"--root",
	"--log",
	"--log-format",
	"--criu",
	"--console-socket",
	"--pid-file",
}

var (
	errNoProcess      = errors.New("process: missing or not a JSON object")
	errNoCapabilities = errors.New("no capabilities in the spec")

	errJoiningPIDNamespace = errors.New("--pid=host, --pid=container requires CAP_SYS_PTRACE")
)

type specKind int

const (
	configSpec specKind = iota
	execSpec
)

func runRunc() {
	if index := findCommandIndex(os.Args); index >= 0 {
		switch command := os.Args[index]; command {
		case "create", "run":
			bundlePath, ok := findOptionValue(os.Args, "--bundle")
			if !ok {
				die(fmt.Errorf("%s without --bundle", command))
			}

			specFile := filepath.Join(bundlePath, "config.json")

			spec, err := readSpec(specFile)
			if err != nil {
				die(err)
			}

			if err := prepareStagingMounts(spec, false); err != nil {
				die(err)
			}

			if err := rewriteSpec(spec, configSpec, specFile); err != nil {
				die(err)
			}

		case "start":
			id, ok := firstArgument(os.Args, index+1)
			if !ok {
				die(errors.New("start requires a container id"))
			}

			stateRootPath := defaultStateRoot
			if v, ok := findOptionValue(os.Args, "--root"); ok {
				stateRootPath = v
			}

			bundlePath, err := findBundlePathForContainerId(stateRootPath, id)
			if err != nil {
				die(err)
			}

			specFile := filepath.Join(bundlePath, "config.json")

			spec, err := readSpec(specFile)
			if err != nil {
				die(err)
			}

			if err := prepareStagingMounts(spec, true); err != nil {
				die(err)
			}

		case "exec":
			// without --process the specPath settings come from flags, which we
			// do not currently handle
			specPath, ok := findOptionValue(os.Args, "--process")
			if !ok {
				die(errors.New("exec requires --process"))
			}

			spec, err := readSpec(specPath)
			if err != nil {
				die(err)
			}

			if err := rewriteSpec(spec, execSpec, specPath); err != nil {
				die(err)
			}
		}
	}

	// runc does not care what argv[0] says, but it should look like itself
	argv := append([]string{}, os.Args...)
	argv[0] = runcPath

	if err := syscall.Exec(runcPath, argv, os.Environ()); err != nil {
		fmt.Fprintf(os.Stderr, "%s: exec %s: %v\n", prog, runcPath, err)
		os.Exit(127)
	}
}

// die reports error like runc does.
func die(err error) {
	if path, ok := findOptionValue(os.Args, "--log"); ok {
		line, _ := encode(map[string]any{
			"level": "error",
			"msg":   err.Error(),
			"time":  time.Now().Format(time.RFC3339),
		})

		os.WriteFile(path, append(line, '\n'), 0o600)
	}

	fmt.Fprintf(os.Stderr, "%s: %v\n", prog, err)
	os.Exit(1)
}

// finds the position of the runc subcommand, skipping the global options before it.
func findCommandIndex(args []string) int {
	for i := 1; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			return i
		}

		for _, option := range valueOptions {
			if args[i] == option {
				i++
				break
			}
		}
	}

	return -1
}

// finds --name value or --name=value anywhere on the command line.
func findOptionValue(args []string, name string) (string, bool) {
	for i := 1; i < len(args); i++ {
		if value, ok := strings.CutPrefix(args[i], name+"="); ok {
			return value, true
		}

		if args[i] == name && i+1 < len(args) {
			return args[i+1], true
		}
	}

	return "", false
}

// finds the first argument that is not an option value at or after index.
func firstArgument(args []string, index int) (string, bool) {
	for ; index < len(args); index++ {
		if arg := args[index]; arg != "" && !strings.HasPrefix(arg, "-") {
			return arg, true
		}

		for _, option := range valueOptions {
			if args[index] == option {
				index++
				break
			}
		}
	}

	return "", false
}

func findBundlePathForContainerId(stateRootPath, containerId string) (string, error) {
	path := filepath.Join(stateRootPath, containerId, "state.json")

	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	var state struct {
		Config struct {
			Labels []string `json:"labels"`
		} `json:"config"`
	}

	if err := decodeJson(raw, &state); err != nil {
		return "", fmt.Errorf("%s: %v", path, err)
	}

	var bundle string

	for _, label := range state.Config.Labels {
		if value, ok := strings.CutPrefix(label, "bundle="); ok {
			bundle = value
		}
	}

	if bundle == "" {
		return "", fmt.Errorf("%s: no bundle", path)
	}

	return bundle, nil
}

func rewriteSpec(spec map[string]any, kind specKind, targetFile string) error {
	if err := rewriteCapabilities(spec, kind); err != nil {
		return err
	}

	if kind == configSpec {
		if err := rewritePIDNamespace(spec); err != nil {
			return err
		}
	}

	out, err := encode(spec)
	if err != nil {
		return fmt.Errorf("%s: %v", targetFile, err)
	}

	return os.WriteFile(targetFile, out, 0o600)
}

func readSpec(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	if len(raw) == 0 {
		return nil, fmt.Errorf("%s: unexpected size", path)
	}

	var doc map[string]any
	if err := decodeJson(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}

	return doc, nil
}

// rewriteCapabilities replaces the "exiting" capability object or fail if it didn't
func rewriteCapabilities(doc map[string]any, kind specKind) error {
	holder := doc

	if kind == configSpec {
		process, ok := doc["process"].(map[string]any)
		if !ok {
			return errNoProcess
		}

		holder = process
	}

	if _, ok := holder["capabilities"]; !ok {
		return errNoCapabilities
	}

	holder["capabilities"] = map[string]any{
		"bounding":  tenantCapabilities,
		"effective": tenantCapabilities,
		"permitted": tenantCapabilities,
	}

	return nil
}

// rewritePIDNamespace: when using --pid=host we give it the tenant's pid namespace.
func rewritePIDNamespace(doc map[string]any) error {
	linux, ok := doc["linux"].(map[string]any)
	if !ok {
		return nil
	}

	namespaces, ok := linux["namespaces"].([]any)
	if !ok {
		return nil
	}

	for _, namespace := range namespaces {
		entry, _ := namespace.(map[string]any)

		// in the unlikely event that the namespace is not map[string]any, the
		// entry will be `nil` and indexing it will give us an empty string.
		// this way we do not waste cycles checking that case.
		if kind, _ := entry["type"].(string); kind == "pid" {
			if path, _ := entry["path"].(string); path == "" {
				return nil
			}

			return requirePtrace()
		}
	}

	entry := map[string]any{"type": "pid", "path": tenantPIDNamespace}
	linux["namespaces"] = append([]any{entry}, namespaces...)

	return requirePtrace()
}

func requirePtrace() error {
	if effectiveCapability(capSysPtrace) {
		return nil
	}

	return errJoiningPIDNamespace
}

// effectiveCapability reports whether the capability is in this process's
// effective set.
func effectiveCapability(number int) bool {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}

	for _, line := range strings.Split(string(status), "\n") {
		value, ok := strings.CutPrefix(line, "CapEff:")
		if !ok {
			continue
		}

		mask, err := strconv.ParseUint(strings.TrimSpace(value), 16, 64)

		return err == nil && mask&(1<<number) != 0
	}

	return false
}

// encode is json.Marshal without HTML escaping.
func encode(doc any) ([]byte, error) {
	var buffer bytes.Buffer

	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(doc); err != nil {
		return nil, err
	}

	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}
