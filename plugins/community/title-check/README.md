# Title check (`tv.maktaba.community.hamzalabs.title-check`)

A small Maktaba plugin, and the first one sent through the plugin store end to end. After
each scan of a library (`library.scanned`), it reads the library's video titles and counts
the ones that still look like raw file names:

| Issue | Example |
|---|---|
| `empty` | an empty title |
| `extension` | `Lecture 3 - Algebra.mp4` |
| `separators` | `family_trip_summer`, `The.Long.Road.2019` |
| `release_tags` | `1080p`, `x264`, `WEBRip` |
| `spacing` | leading, trailing or double spaces |

The counts and up to 10 examples are the job's summary. It asks for `library.read` only,
writes nothing and keeps no data. Rust, `no_std`, about 70 KB.

## Building

With [`mkp`](../../../docs/developers/plugins/testing-and-packaging.md) and rustup (it installs
the Rust release `rust-toolchain.toml` names, the one the store rebuilds with):

```sh
mkp build .
mkp test package --stage check_titles --fixtures fixtures/library.json
mkp test package --stage check_titles --fixtures fixtures/empty-library.json
```

For the store, with your signing key (`mkp keys new`):

```sh
mkp pack package title-check-1.0.0.mkplugin --key <key id>
mkp source . title-check-1.0.0-source.tar.zst
```

CI builds it and checks its answers on both fixtures (`check.sh`).
