FROM mcr.microsoft.com/devcontainers/typescript-node:24-trixie

RUN sh -c "$(curl --location https://taskfile.dev/install.sh)" -- -d -b ~/.local/bin

# Rust toolchain for development. Build browser WASM on the host before packaging.
USER node
RUN curl -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain none
ENV PATH="/home/node/.cargo/bin:${PATH}"
USER root
