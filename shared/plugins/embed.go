// Package plugins holds the files every reader of a Maktaba plugin shares (Epic 54,
// story 54.01 §3): the manifest schema, the capability and event lists and the WIT world.
// Go embeds them from here; Rust include_str!s them; the pipeline and the TypeScript SDK
// keep checked copies (make plugins-sync).
package plugins

import _ "embed"

// ManifestSchema is manifest.schema.json.
//
//go:embed manifest.schema.json
var ManifestSchema []byte

// Capabilities is capabilities.toml.
//
//go:embed capabilities.toml
var Capabilities []byte

// Events is events.toml.
//
//go:embed events.toml
var Events []byte

// ReservedStages is reserved_stages.txt: the stage names only Maktaba's own plugins may
// define (story 54.22 §1).
//
//go:embed reserved_stages.txt
var ReservedStages []byte

// WIT is the maktaba:plugin world.
//
//go:embed wit/maktaba-plugin.wit
var WIT []byte

// PluginsRoot is plugins-root.json, the plugin root keys every home trusts (story 54.14
// §1). Until the owner makes the two offline root keys it holds none, and nothing a store
// signed verifies; test builds (-tags e2etrust) read MAKTABA_E2E_PLUGINS_ROOT instead
// (pluginsig.EmbeddedRoot).
//
//go:embed plugins-root.json
var PluginsRoot []byte

// RevokedEmbedded is the revocation list as of this release's build (54.14 §4), "null"
// when the release carries none. StoreKeysEmbedded is store-keys.json as of the build, so a
// home that never reached the store can still verify a store-signed file (README §6.4).
//
//go:embed revoked-embedded.json
var RevokedEmbedded []byte

//go:embed store-keys-embedded.json
var StoreKeysEmbedded []byte

// MaktabaKeys is maktaba-keys.json: the developer keys of Maktaba's own plugins, pinned in
// the signed server binary (story 54.45 §3). Empty until the key is made, so no store
// package of a Maktaba plugin is trusted before then.
//
//go:embed maktaba-keys.json
var MaktabaKeys []byte

// FlowSchema is flow.schema.json (story 54.39 §1).
//
//go:embed flow.schema.json
var FlowSchema []byte

// FlowMessages is flow-messages.json: the flow check's codes in English and Arabic.
//
//go:embed flow-messages.json
var FlowMessages []byte

// FirstParty is firstparty.json: Maktaba's own plugins as this release built them (story
// 54.22 §2, tools/plugins/bundle.py): each manifest, its strings and its compiled
// statements. Only what is embedded here is ever trusted.
//
//go:embed firstparty.json
var FirstParty []byte

// ScreenSchema is screen.schema.json: a plugin screen, screen@1 (Epic 62 story 62.01 §2).
//
//go:embed screen.schema.json
var ScreenSchema []byte

// ScreenRoutes is screen-routes.json: per first-party plugin, the path prefixes its screens
// may use and the core paths it replaces (Epic 62 README §5.5).
//
//go:embed screen-routes.json
var ScreenRoutes []byte

// HostOps is hostops.json: the host operations a trusted action may name, written from the
// Go registry (api/internal/plugins/hostops, story 62.02). Empty until that registry exists.
//
//go:embed hostops.json
var HostOps []byte

// CoreRoutes is core-routes.json: the web app's signed-in server routes
// (web/src/serverRoutes.tsx, exported by web/src/serverRoutes.test.tsx). A screen may take
// one only when screen-routes.json lists it under replaces_core.
//
//go:embed core-routes.json
var CoreRoutes []byte

// WriteRevertible is write_revertible.sql: whether a plugin's attributed write w is still
// revertible (its target holds the plugin's value) or was changed since (Epic 62 story
// 62.06 §2). One Postgres boolean expression over the alias w.
//
//go:embed write_revertible.sql
var WriteRevertible string
