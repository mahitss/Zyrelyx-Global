FROM rust:1.99-bookworm AS build
WORKDIR /src
COPY Cargo.toml Cargo.lock ./
COPY src ./src
RUN cargo build --release --locked

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 65532 --no-create-home app
COPY --from=build /src/target/release/suturehook-policy-engine /usr/local/bin/suturehook-policy-engine
USER app
EXPOSE 8090
ENTRYPOINT ["suturehook-policy-engine"]
