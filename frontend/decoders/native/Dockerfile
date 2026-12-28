# syntax=docker/dockerfile:1
FROM emscripten/emsdk:6.0.0@sha256:9eed2e47b4206928b22f99d2917013ad5462d777bb24cb546a652729896badd8 AS builder
RUN apt-get update && apt-get install -y --no-install-recommends autoconf automake libtool texinfo unzip && rm -rf /var/lib/apt/lists/*
ARG JOBS=4
ENV JOBS=$JOBS
COPY native /src/native
COPY libraw/preview.cpp /src/libraw/preview.cpp
RUN bash /src/native/build.sh /out
FROM scratch
COPY --from=builder /out /
