#!/bin/sh
# Runs the test suite of this module inside a minimal Alpine container and
# validates the SIMD kernels of the amd64 build under QEMU (AVX2+FMA).
#
#   scripts/test-alpine.sh          tests only
#   scripts/test-alpine.sh --bench  tests + comparative benchmarks (native arm64)
#
# Steps:
#   1. arm64 binary, native Alpine            -> full suite, scalar kernels
#   2. amd64 binary, default emulation        -> full suite, scalar fallback
#   3. amd64 binary under qemu-x86_64 -cpu max -> full suite, AVX2+FMA kernels
#      (needs qemu-x86_64-static v7.2+, downloaded on first run)
#   4. with --bench: mine vs bbrks vs buckket on native arm64
#
# Requirements: docker, go (1.26+ with GOEXPERIMENT=simd support), curl, tar.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
TMP=${TMPDIR:-/tmp}/blurhash-alpine
ALPINE=${ALPINE:-alpine:3.22}
QEMU_VERSION=${QEMU_VERSION:-v7.2.0-1}
QEMU="$TMP/qemu-x86_64-static"
BENCH=0
[ "${1:-}" = "--bench" ] && BENCH=1
mkdir -p "$TMP"

echo "==> building static test binaries (CGO_ENABLED=0)"
(cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o "$TMP/blurhash_arm64.test" .)
(cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOEXPERIMENT=simd go test -c -o "$TMP/blurhash_amd64.test" .)

echo "==> [1/3] arm64 native on $ALPINE"
docker run --rm --platform linux/arm64 -v "$TMP":/t:ro "$ALPINE" \
	/t/blurhash_arm64.test -test.count=1

echo "==> [2/3] amd64 on $ALPINE, default emulation (no AVX2 -> scalar fallback)"
docker run --rm --platform linux/amd64 -v "$TMP":/t:ro "$ALPINE" \
	/t/blurhash_amd64.test -test.count=1

if [ ! -x "$QEMU" ]; then
	echo "==> downloading qemu-x86_64-static $QEMU_VERSION"
	curl -fsSL --max-time 120 -o "$QEMU" \
		"https://github.com/multiarch/qemu-user-static/releases/download/$QEMU_VERSION/qemu-x86_64-static"
	chmod +x "$QEMU"
fi
echo "==> [3/3] amd64 with AVX2+FMA on $ALPINE (qemu-x86_64-static -cpu max)"
docker run --rm --platform linux/amd64 -v "$TMP":/t:ro "$ALPINE" \
	/t/qemu-x86_64-static -cpu max /t/blurhash_amd64.test -test.count=1
docker run --rm --platform linux/amd64 -v "$TMP":/t:ro "$ALPINE" \
	/t/qemu-x86_64-static -cpu max /t/blurhash_amd64.test -test.count=1 \
	-test.v -test.run 'TestSIMDKernelsMatchScalar' | grep -E 'vector kernels active|^(PASS|FAIL)'

if [ "$BENCH" = 1 ]; then
	echo "==> benchmarks on native arm64 on $ALPINE (scalar kernels; this host is arm64)"
	docker run --rm --platform linux/arm64 -v "$TMP":/t:ro "$ALPINE" \
		/t/blurhash_arm64.test -test.count=1 -test.run '^$' \
		-test.bench 'Benchmark(Encode|Decode)/(mine|mine-seq|mine-reuse|bbrks|buckket)/(256x256|1024x768|1920x1080)$' \
		-test.benchtime=1s
fi
