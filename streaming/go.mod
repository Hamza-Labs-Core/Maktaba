module github.com/Hamza-Labs-Core/Maktaba/streaming

go 1.26.0

toolchain go1.26.12

// No multipath TCP on our listeners (Go 1.24+ turns it on by default): it was the path
// into CVE-2026-98432, the Linux IPv4 TCP use-after-free (docs/security/advisories/2026-11-01-linux-tcp-uaf.md).
godebug multipathtcp=0

require (
	github.com/Hamza-Labs-Core/Maktaba/shared/components v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/go/clientip v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/health/go v0.0.0
	github.com/Hamza-Labs-Core/Maktaba/shared/log/go v0.0.0
	github.com/coder/websocket v1.8.17
	github.com/go-chi/chi/v5 v5.5.0
	github.com/google/uuid v1.6.0
	github.com/jackc/pgx/v5 v5.13.0
	golang.org/x/net v0.65.0
	golang.org/x/sync v0.25.0
	golang.org/x/sys v0.51.0
	golang.org/x/text v0.45.0
	google.golang.org/grpc v1.86.0
)

require github.com/BurntSushi/toml v1.6.0 // indirect

require (
	github.com/Hamza-Labs-Core/Maktaba/shared/go/ports v0.0.0
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260921155816-b14227669459 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/Hamza-Labs-Core/Maktaba/shared/components => ../shared/components

replace github.com/Hamza-Labs-Core/Maktaba/shared/health/go => ../shared/health/go

replace github.com/Hamza-Labs-Core/Maktaba/shared/log/go => ../shared/log/go

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/ports => ../shared/go/ports

replace github.com/Hamza-Labs-Core/Maktaba/shared/go/clientip => ../shared/go/clientip
