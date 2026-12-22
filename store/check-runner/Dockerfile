# The isolated runner as a Cloudflare Container (story 54.16 §1, #756): the store's
# CheckRunner Durable Object starts it per submission with outbound internet off, no Worker
# secret and no binding, hands it the package and source on port 8080 (serve.py), and gets
# run.sh's report back (RUNNER = "containers", store/README.md). The CI fallback
# (store-check-runner.yml) runs the same run.sh.
#
# The Rust release it builds mkp with and rebuilds plugins with (C10) is the pinned one
# (rust-version.sh), whatever release the base image carries.
FROM rust:1-trixie AS mkp
WORKDIR /src
COPY plugind /src/plugind
COPY shared/plugins /src/shared/plugins
COPY store/check-runner/rust-version.sh /src/store/check-runner/rust-version.sh
RUN set -eu; v="$(store/check-runner/rust-version.sh)"; \
    rustup toolchain install "$v" --profile minimal --target wasm32-wasip2 --no-self-update; \
    cp -a "$(rustup run "$v" rustc --print sysroot)" /opt/rust; \
    cd plugind && PATH="/opt/rust/bin:$PATH" cargo build --locked --release -p mkp

# trixie: safe_extract.py needs Python's tar filters (3.12; bookworm's 3.11.2 has none)
FROM debian:trixie-slim
# gcc and libc6-dev: cargo links a dependency's build scripts and macros for this machine
RUN apt-get update \
    && apt-get install -y --no-install-recommends clamav zstd python3 ca-certificates gcc libc6-dev \
    && rm -rf /var/lib/apt/lists/*
# no signatures yet is not a failed image: C7 then says ClamAV did not run
RUN freshclam --quiet || true
COPY --from=mkp /opt/rust /opt/rust
COPY --from=mkp /src/plugind/target/release/mkp /usr/local/bin/mkp
COPY store/check-runner /runner
RUN useradd --system --uid 10001 runner
ENV PATH="/opt/rust/bin:/usr/local/bin:/usr/bin:/bin"
# each tool runs here, or the image does not build
RUN cargo --version && rustc --version && mkp --version && clamscan --version \
    && python3 -c 'import sys, tarfile; sys.exit(not hasattr(tarfile, "data_filter"))'
USER runner
EXPOSE 8080
ENTRYPOINT ["python3", "/runner/serve.py", "8080"]
