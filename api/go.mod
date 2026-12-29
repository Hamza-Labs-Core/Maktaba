module github.com/Hamza-Labs-Core/Maktaba/api

go 1.26.0

toolchain go1.26.12

// No multipath TCP on our listeners (Go 1.24+ turns it on by default): it was the path
// into CVE-2026-98432, the Linux IPv4 TCP use-after-free (docs/security/advisories/2026-11-01-linux-tcp-uaf.md).
godebug multipathtcp=0

require (
	github.com/Hamza-Labs-Core/Maktaba/shared/components v0.0.0-00010101000000-000000000000
	github.com/Hamza-Labs-Core/Maktaba/shared/errrpt/go v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/go/clientip v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/go/componentpack v0.0.0-00010101000000-000000000000
	github.com/Hamza-Labs-Core/Maktaba/shared/go/releaseverify v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/health/go v0.0.0-00010101000000-000000000000
	github.com/Hamza-Labs-Core/Maktaba/shared/log/go v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/metrics/go v0.0.0-00010101000000-000000000000
	github.com/Hamza-Labs-Core/Maktaba/shared/tracing/go v0.0.0-00010101000000-000000000000
	github.com/coder/websocket v1.8.17
	github.com/go-chi/chi/v5 v5.5.0
	github.com/go-playground/validator/v10 v10.30.6
	github.com/godbus/dbus/v5 v5.2.4
	github.com/google/uuid v1.6.0
	github.com/grandcat/zeroconf v1.0.0
	github.com/graph-gophers/graphql-go v1.11.2
	github.com/jackpal/gateway v1.2.5
	github.com/lib/pq v1.12.3
	github.com/miekg/dns v1.1.74
	github.com/modelcontextprotocol/go-sdk v1.9.1
	github.com/pressly/goose/v3 v3.30.2
	github.com/sigstore/sigstore-go v1.3.0
	github.com/vektah/gqlparser/v2 v2.5.67
	golang.org/x/crypto v0.62.0
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
	golang.org/x/text v0.45.0
	golang.org/x/time v0.16.0
	google.golang.org/grpc v1.86.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/ProtonMail/go-crypto v1.4.1 // indirect
	github.com/cenkalti/backoff/v7 v7.0.3 // indirect
	github.com/cloudflare/circl v1.6.3 // indirect
	github.com/go-openapi/core/json v0.0.5 // indirect
	github.com/go-openapi/go-yaml v0.0.8 // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/pandatix/go-abnf v0.5.5 // indirect
	github.com/sassoftware/relic/v8 v8.2.0 // indirect
	github.com/segmentio/asm v1.2.1 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/oauth2 v0.38.0 // indirect
)

require (
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/agnivade/levenshtein v1.2.2 // indirect
	github.com/asaskevich/govalidator v0.0.0-20230301143203-a9d515a09cc2 // indirect
	github.com/cenkalti/backoff v2.2.1+incompatible // indirect
	github.com/cyberphone/json-canonicalization v0.0.0-20241213102144-19d51d7fe467 // indirect
	github.com/digitorus/pkcs7 v0.0.0-20230818184609-3a137a874352 // indirect
	github.com/digitorus/timestamp v0.0.0-20231217203849-220c5c2851b7 // indirect
	github.com/go-openapi/analysis v1.0.5 // indirect
	github.com/go-openapi/errors v0.22.9 // indirect
	github.com/go-openapi/jsonpointer v1.0.4 // indirect
	github.com/go-openapi/jsonreference v1.0.4 // indirect
	github.com/go-openapi/loads v0.27.0 // indirect
	github.com/go-openapi/runtime v0.35.0 // indirect
	github.com/go-openapi/runtime/server-middleware v0.35.0 // indirect
	github.com/go-openapi/spec v1.0.4 // indirect
	github.com/go-openapi/strfmt v0.28.1 // indirect
	github.com/go-openapi/swag/conv v0.31.0 // indirect
	github.com/go-openapi/swag/fileutils v0.31.0 // indirect
	github.com/go-openapi/swag/jsonutils v0.31.0 // indirect
	github.com/go-openapi/swag/loading v0.31.0 // indirect
	github.com/go-openapi/swag/mangling v0.31.0 // indirect
	github.com/go-openapi/swag/pools v0.31.0 // indirect
	github.com/go-openapi/swag/stringutils v0.31.0 // indirect
	github.com/go-openapi/swag/typeutils v0.31.0 // indirect
	github.com/go-openapi/swag/yamlutils v0.31.0 // indirect
	github.com/go-openapi/validate v1.1.0 // indirect
	github.com/go-viper/mapstructure/v2 v2.6.0 // indirect
	github.com/google/certificate-transparency-go v1.3.3 // indirect
	github.com/google/go-containerregistry v0.21.7 // indirect
	github.com/in-toto/attestation v1.2.0 // indirect
	github.com/in-toto/in-toto-golang v0.11.0 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/jedisct1/go-minisign v0.0.0-20211028175153-1c139d1cc84b // indirect
	github.com/klauspost/compress v1.21.0
	github.com/kylelemons/godebug v1.1.0 // indirect
	github.com/oklog/ulid/v2 v2.1.2 // indirect
	github.com/opencontainers/go-digest v1.0.0 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/secure-systems-lab/go-securesystemslib v0.11.0 // indirect
	github.com/shibumi/go-pathspec v1.3.0 // indirect
	github.com/sigstore/protobuf-specs v0.5.2 // indirect
	github.com/sigstore/rekor v1.5.4 // indirect
	github.com/sigstore/rekor-tiles/v2 v2.3.0 // indirect
	github.com/sigstore/sigstore v1.10.9 // indirect
	github.com/sigstore/timestamp-authority/v2 v2.1.3 // indirect
	github.com/spf13/cobra v1.10.2 // indirect
	github.com/spf13/pflag v1.0.10 // indirect
	github.com/theupdateframework/go-tuf v0.7.0 // indirect
	github.com/theupdateframework/go-tuf/v2 v2.4.2 // indirect
	github.com/transparency-dev/formats v0.1.1 // indirect
	github.com/transparency-dev/merkle v0.0.2 // indirect
	github.com/youmark/pkcs8 v0.0.0-20240726163527-a2c0da244d78 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/mod v0.43.0 // indirect
	k8s.io/klog/v2 v2.140.0 // indirect
)

require (
	github.com/Hamza-Labs-Core/Maktaba/shared/go/layout v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/go/mediaaccess v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/go/pagetheme v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/go/ports v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/plugins v0.0.0
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/cenkalti/backoff/v5 v5.0.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/gabriel-vasile/mimetype v1.4.16 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/go-playground/locales v0.14.2 // indirect
	github.com/go-playground/universal-translator v0.18.2 // indirect
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.34.0 // indirect
	github.com/leodido/go-urn v1.5.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/mfridman/interpolate v0.2.0 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/prometheus/client_golang v1.25.0
	github.com/prometheus/client_model v0.6.3
	github.com/prometheus/common v0.74.0
	github.com/prometheus/procfs v0.23.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	go.opentelemetry.io/proto/otlp v1.11.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/net v0.65.0
	golang.org/x/sync v0.25.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20261202194610-22e8acf14972 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261202194610-22e8acf14972 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	modernc.org/libc v1.80.2 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.64.0
)

replace github.com/Hamza-Labs-Core/Maktaba/shared/errrpt/go => ../shared/errrpt/go

replace github.com/Hamza-Labs-Core/Maktaba/shared/health/go => ../shared/health/go

replace github.com/Hamza-Labs-Core/Maktaba/shared/log/go => ../shared/log/go

replace github.com/Hamza-Labs-Core/Maktaba/shared/metrics/go => ../shared/metrics/go

replace github.com/Hamza-Labs-Core/Maktaba/shared/tracing/go => ../shared/tracing/go

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/releaseverify => ../shared/go/releaseverify

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/componentpack => ../shared/go/componentpack

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/layout => ../shared/go/layout

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/pagetheme => ../shared/go/pagetheme

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/ports => ../shared/go/ports

replace github.com/Hamza-Labs-Core/Maktaba/shared/components => ../shared/components

replace github.com/Hamza-Labs-Core/Maktaba/shared/plugins => ../shared/plugins

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/mediaaccess => ../shared/go/mediaaccess

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/clientip => ../shared/go/clientip
