#!/usr/bin/env bash
# usage: image-published.sh NAME TAG
# Prints published=true or published=false for ghcr.io/NAME:TAG, signed in with
# REGISTRY_USER and REGISTRY_PASSWORD. It prints false only when the registry
# says it doesn't have the image, and fails on any other answer.
set -euo pipefail
name=$1 tag=$2
registry=${REGISTRY:-https://ghcr.io}

# Asked for as a push asks. A token for pulling only is refused while the
# package doesn't exist yet, which would stop the first publish.
answer=$(curl --silent --show-error --fail --max-time 30 \
	--user "$REGISTRY_USER:$REGISTRY_PASSWORD" \
	"$registry/token?service=ghcr.io&scope=repository:$name:pull,push")
token=$(sed -n 's/.*"token":"\([^"]*\)".*/\1/p' <<<"$answer")

# Every kind of manifest is accepted, because a registry can answer "not found"
# for a kind the request leaves out.
answer=$(curl --silent --show-error --max-time 30 --write-out '\n%{http_code}' \
	--header "Authorization: Bearer $token" \
	--header 'Accept: application/vnd.oci.image.index.v1+json' \
	--header 'Accept: application/vnd.oci.image.manifest.v1+json' \
	--header 'Accept: application/vnd.docker.distribution.manifest.list.v2+json' \
	--header 'Accept: application/vnd.docker.distribution.manifest.v2+json' \
	"$registry/v2/$name/manifests/$tag")
status=${answer##*$'\n'}

if [[ $status == 200 ]]; then
	echo published=true
elif [[ $status == 404 && $answer =~ \"(MANIFEST_UNKNOWN|NAME_UNKNOWN)\" ]]; then
	echo published=false
else
	printf "can't tell whether %s:%s is published: %s\n" "$name" "$tag" "$answer" >&2
	exit 1
fi
