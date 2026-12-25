#!/bin/bash
# Copyright 2026 Aaron Perez Sanchez <aaronperezsanchez@hotmail.com>
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Package the files needed to run vesselbox from source as release archives.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-$(git -C "$ROOT" describe --tags --always)}"
VERSION="${VERSION#v}"
DIST="$ROOT/dist"
NAME="vesselbox-$VERSION"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

FILES=(
    LICENSE
    README.md
    compose.yaml
    vesselbox.json
    vesselbox.yaml
    scripts/create-vesselbox.sh
)

for file in "${FILES[@]}"; do
    if [ ! -f "$ROOT/$file" ]; then
        echo "missing release file: $file" >&2
        exit 1
    fi
done

mkdir -p "$STAGE/$NAME/scripts" "$DIST"
for file in "${FILES[@]}"; do
    cp -p "$ROOT/$file" "$STAGE/$NAME/$file"
done

# Pin the packaged compose configuration to the images of this release.
sed -i \
    -e "s|ghcr.io/aaronps/vesselbox/vesselbox:latest|ghcr.io/aaronps/vesselbox/vesselbox:${VERSION}|" \
    -e "s|ghcr.io/aaronps/vesselbox/vesselbox:dind|ghcr.io/aaronps/vesselbox/vesselbox:${VERSION}-dind|" \
    "$STAGE/$NAME/vesselbox.yaml"

tar -C "$STAGE" -czf "$DIST/$NAME.tar.gz" "$NAME"
(cd "$STAGE" && zip -qr "$DIST/$NAME.zip" "$NAME")

echo "$DIST/$NAME.tar.gz"
echo "$DIST/$NAME.zip"
