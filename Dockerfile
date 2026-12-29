# syntax=docker/dockerfile:1
#
# Builds a static test binary on golang:1.26-alpine and runs it on a minimal
# Alpine image (no Go toolchain in the final image).
#
#   docker build -t blurhash-alpine .
#   docker run --rm blurhash-alpine -test.count=1
#   docker run --rm blurhash-alpine -test.count=1 -test.run '^$' -test.bench . -test.benchtime=1s
#
# amd64 with the experimental SIMD kernels:
#   docker build --platform linux/amd64 --build-arg GOEXPERIMENT=simd -t blurhash-alpine-amd64 .
#   docker run --rm --platform linux/amd64 blurhash-alpine-amd64 -test.count=1
#
# Note: Docker Desktop's default amd64 emulation (Rosetta) has no AVX2, so the
# amd64 binary runs the scalar fallback there. To exercise the AVX2+FMA kernels
# use scripts/test-alpine.sh, which runs the binary under qemu-x86_64 -cpu max.

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
ARG GOEXPERIMENT
ENV GOEXPERIMENT=${GOEXPERIMENT} CGO_ENABLED=0
RUN go test -c -o /out/blurhash.test .

FROM alpine:3.22
COPY --from=build /out/blurhash.test /blurhash.test
ENTRYPOINT ["/blurhash.test"]
CMD ["-test.count=1"]
