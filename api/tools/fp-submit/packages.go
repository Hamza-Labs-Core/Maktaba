package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/componentpack"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/fppackage"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginsig"
)

// developerKey is Maktaba's key: it signs the requests here, and signed the packages before.
type developerKey struct {
	id   string
	priv ed25519.PrivateKey
}

func readKey(file string) (developerKey, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return developerKey{}, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return developerKey{}, fmt.Errorf("the key is not a 32-byte seed in base64")
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return developerKey{id: pluginsig.KeyID(priv.Public().(ed25519.PublicKey)), priv: priv}, nil
}

// pack is one package to submit.
type pack struct {
	id, version, folder string
	data                []byte
	source              []byte
}

func (p pack) sha256() string {
	s := sha256.Sum256(p.data)
	return hex.EncodeToString(s[:])
}

// readPackages answers the package of every plugin a release carries, each checked as far as
// the store checks its signature: its files are those of its files.json, and developer.sig is
// keyID's over them for this id and version. keyID must be one this release's servers trust.
func readPackages(dir, version, keyID string) ([]pack, error) {
	pinned, err := fppackage.MaktabaKeyIDs()
	if err != nil {
		return nil, err
	}
	if !slices.Contains(pinned, keyID) {
		return nil, fmt.Errorf("the key %s is not in shared/plugins/maktaba-keys.json: no server of this release would accept its packages", keyID)
	}
	plugins, err := firstparty.Plugins()
	if err != nil {
		return nil, err
	}
	var out []pack
	for _, fp := range plugins {
		if firstparty.IsCore(fp) {
			continue
		}
		p, err := readPackage(dir, fp, version, keyID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", firstparty.PackageName(fp.ID, version), err)
		}
		out = append(out, p)
	}
	return out, nil
}

func readPackage(dir string, fp *firstparty.FirstParty, version, keyID string) (pack, error) {
	data, err := os.ReadFile(filepath.Join(dir, firstparty.PackageName(fp.ID, version)))
	if err != nil {
		return pack{}, err
	}
	tmp, err := os.MkdirTemp("", "fp-submit-")
	if err != nil {
		return pack{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	u, err := componentpack.UnpackPlugin(bytes.NewReader(data), filepath.Join(tmp, "p"), componentpack.PluginExpect{})
	if err != nil {
		return pack{}, err
	}
	if len(u.DeveloperSig) == 0 {
		return pack{}, fmt.Errorf("the package is not signed")
	}
	r, err := pluginsig.VerifyPackage(pluginsig.Package{PluginID: fp.ID, Version: version, FilesJSON: u.FilesJSON, DeveloperSig: u.DeveloperSig}, nil)
	if err != nil {
		return pack{}, err
	}
	if r.DeveloperKeyID != keyID {
		return pack{}, fmt.Errorf("signed by %s, not by the key of this run (%s)", r.DeveloperKeyID, keyID)
	}
	return pack{id: fp.ID, version: version, folder: fp.Folder, data: data}, nil
}

// sourcePaths is what builds a plugin's package besides its own folder: tools/plugins/build.py
// run in the archive writes the package again, byte for byte (TestTheSourceArchiveBuildsThePackage).
var sourcePaths = []string{
	"LICENSE",
	"tools/plugins",
	"plugins/sdk/python",
	"shared/plugins",
	"shared/components",
	"shared/go/componentpack",
	"pipeline/src/maktaba_pipeline/__init__.py",
	"pipeline/src/maktaba_pipeline/model_dirs.py",
	"pipeline/src/maktaba_pipeline/plugins",
}

// sourceArchive is a plugin's source at rev, as the tar.zst the store keeps for its reviewers.
func sourceArchive(ctx context.Context, repo, rev, folder string) ([]byte, error) {
	args := append([]string{"-C", repo, "archive", "--format=tar", rev, "--", "plugins/first-party/" + folder}, sourcePaths...)
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // fixed paths; rev is the workflow's
	var errs bytes.Buffer
	cmd.Stderr = &errs
	tar, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("the source of %s: git archive: %w: %s", folder, err, strings.TrimSpace(errs.String()))
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression), zstd.WithEncoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	defer func() { _ = enc.Close() }()
	return enc.EncodeAll(tar, nil), nil
}

// notes is what the store shows for the version, in English and Arabic.
func notes(version string) (en, ar string) {
	url := "https://github.com/Hamza-Labs-Core/Maktaba/releases/tag/v" + version
	return fmt.Sprintf("The version for Maktaba %s. It installs on that version of Maktaba only. What changed: %s", version, url),
		fmt.Sprintf("الإصدار الخاص بمكتبة %s، ولا يُثبَّت إلا على هذا الإصدار من مكتبة. ما الذي تغيّر: %s", version, url)
}
