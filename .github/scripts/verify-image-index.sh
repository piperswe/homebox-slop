#!/usr/bin/env bash
set -euo pipefail

# Each source index has one runnable platform and one BuildKit attestation.
# The combined index must retain both source indexes' child descriptors.
jq -en --slurpfile amd64 "$1" --slurpfile arm64 "$2" --slurpfile combined "$3" '
  def valid_source($arch):
    (.manifests | length) == 2 and
    all(.manifests[]; .digest | test("^sha256:[a-f0-9]{64}$")) and
    ([.manifests[] | select(.platform.os == "linux" and .platform.architecture == $arch)]
        | length) == 1 and
    ([.manifests[] | select(
        .platform.os == "unknown" and .platform.architecture == "unknown" and
        .annotations["vnd.docker.reference.type"] == "attestation-manifest"
    )] | length) == 1 and
    (first(.manifests[] | select(.platform.os == "unknown")).annotations["vnd.docker.reference.digest"] ==
     first(.manifests[] | select(.platform.os == "linux")).digest);
  def descriptors:
    map({digest, os: .platform.os, arch: .platform.architecture,
         subject: .annotations["vnd.docker.reference.digest"],
         type: .annotations["vnd.docker.reference.type"]}) | sort_by(.digest);
  ($amd64[0] | valid_source("amd64")) and
  ($arm64[0] | valid_source("arm64")) and
  (($combined[0].manifests | descriptors) ==
   (($amd64[0].manifests + $arm64[0].manifests) | descriptors))
'
