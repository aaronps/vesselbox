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

// Busybox style dispatcher.

package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// name under which error messages are reported.
var prog string

func main() {
	prog = filepath.Base(os.Args[0])
	applet := prog

	if !knownApplet(applet) {
		// invoked through the binary itself: vssbox-container-shim <applet> ...
		if len(os.Args) > 1 && knownApplet(os.Args[1]) {
			applet = os.Args[1]
			os.Args = append([]string{applet}, os.Args[2:]...)
			prog = applet
		}
	}

	switch applet {
	case "runc", "vesselbox-runtime":
		runRunc()

	case "vesselbox-dapiproxy":
		runAPIProxy()

	default:
		fmt.Fprintf(os.Stderr, "usage: %s {runc|vesselbox-dapiproxy} ...\n", prog)
		os.Exit(2)
	}
}

func knownApplet(name string) bool {
	switch name {
	case "runc", "vesselbox-runtime", "vesselbox-dapiproxy":
		return true
	}

	return false
}
