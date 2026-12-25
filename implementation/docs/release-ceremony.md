# Offline Release Signing Ceremony and Provenance (M13)

This procedure defines owner-controlled offline/HSM-like key custody, signing
ceremony, reproducibility verification, SBOM/dependency traceability and
offline bundle verification. The production ceremony has **not** been executed
in M13; M13 performed a rehearsal with a disposable Ed25519 key outside the
repository. Do not commit, copy into evidence, or log private key material.

## 1. Key custody model

- **Algorithm:** Ed25519 detached signature over the canonical manifest
  (sorted-key, sorted-artifact JSON) using `scripts/release-tool`.
- **Private key:** 32-byte seed hex, file mode `0600`, generated offline with a
  trusted/build-host-local CSPRNG via `go run ./scripts/release-tool keygen
  --out-dir <offline-dir>`. Store only on dedicated offline/encrypted media or
  an owner-controlled HSM/secure element-equivalent; restrict access to the
  owner/custodian; never place it in the repository, build output directory,
  container image, chat, ticket, shell history or logs. Prefer generating in
  the isolated build environment and moving only public material out.
- **Public key:** distribute out-of-band (trusted channel) for independent
  bundle verification. The `public.key` inside a bundle is for convenience only
  and must not be the sole trust source.
- **Key rotation/revocation:** owner-controlled; publish a new public key
  out-of-band, record old key fingerprint and transition in the ceremony
  record, and regard artifacts signed by a compromised key as untrusted.

## 2. Ceremony inputs (prepare before the ceremony)

From a clean final commit `<SOURCE_COMMIT>` on the build host:

- build host with pinned Go toolchain (1.27.3 Windows or 1.27.5 Linux),
  pinned Core binary v2.14.1 (`9e099131c474a699d2c310bab676d0d717c497f0`,
  SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`,
  size `25313440`), optional Node/npm only if rebuilding SPA;
- offline signing key material and public key;
- `scripts/release-build.ps1` or `scripts/release-build.sh`;
- SBOM/dependency inventory (`docs/provenance-and-dependencies.md` copied into
  bundle as `docs/DEPENDENCY-INVENTORY.md`; `sbom.json` generated);
- release notes (`docs/release-notes-m13.md` becomes `docs/RELEASE-NOTES.md`;
  current candidate notes are for `1.0.0-m13.4`).

## 3. Ceremony steps

1. Confirm clean tree (`git status --porcelain -- .` empty for implementation)
   and record `git rev-parse HEAD`; never build from dirty source unless
   explicitly marked non-release.
2. Set `H2MP_RELEASE_VERSION` (e.g. `1.0.0-m13.4`), `H2MP_MIN_VERSION`,
   `H2MP_BUILD_DATE`/`SOURCE_DATE_EPOCH`, and
   `H2MP_RELEASE_SIGNING_KEY_FILE` (offline key path).
3. Build **twice** into two clean output directories with identical version/
   build date and compare SHA-256 of every artifact, `manifest.json`,
   `manifest.sig`, and deterministic tar.gz. Record both hashes; differences
   must be zero.
4. Sign with `release-tool sign` (the build scripts do this automatically) and
   independently verify with `release-tool verify --dir <bundle> --public-key
   <out-of-band-trusted-pub>`; also run `sha256sum -c SHA256SUMS` inside bundle.
5. Confirm pinned Core identity, absence of private keys/dev assets/secrets,
   SBOM module inventory + Core source/hash/licence traceability, and
   provenance/no-Phase2-copied-code check (`static-check`).
6. Produce the target channel(s): standalone (`h2mp-<version>-linux-amd64`) and
   Agent-only (`h2mp-agent-<version>-linux-amd64`) as needed. Record manifest
   and tar hashes plus public-key fingerprint in the ceremony record.
7. Copy only public artifacts (bundle tar, manifest/sig/SHA256SUMS/public key/
   sbom/release notes) to distribution/evidence; keep private key offline.
8. Owner signs the ceremony record with date, source commit, artifact hashes,
   public-key fingerprint, custody location reference (never key material) and
   operator identity. Publish release only after owner approval; M13 did not
   publish tags/releases.

## 4. Offline bundle verification and install

On the target offline host:

1. Transfer the signed bundle tar and trusted public key via trusted media.
2. Extract and verify:
   `go run ./scripts/release-tool verify --dir <bundle> --public-key <trusted.pub>`
   or `h2mp update verify --bundle <bundle> --public-key <trusted.pub>`
   (non-root CLI), plus `sha256sum -c SHA256SUMS`.
3. Install/upgrade with `h2mp-helper install|upgrade --bundle <bundle>
   --public-key <trusted.pub>`; the installer re-verifies signature/hashes/
   Core/units/platform before any host mutation and refuses unsigned, tampered,
   wrong-key, wrong-arch, unsupported-distro, downgrade or `min_version`-newer
   bundles. For schema-changing upgrades run the helper from the extracted new
   bundle (see `upgrade-and-rollback.md`).
4. Keep `manifest.json`, `manifest.sig`, `public.key`, `sbom.json`, release
   notes and trusted public-key fingerprint with the host records.

## 5. M13 rehearsal record (disposable key only)

> Note: the post-audit M13 remediation (schema 12, step-up, notifications,
> DNS-01 provider surface, retention and rotate-key CLI) is newer than the
> rehearsal artifacts below. The owner-key ceremony MUST rebuild from the final
> clean commit containing those changes; the hashes below are historical
> rehearsal hashes, not final release artifacts.

- Source commit: `a9b4d17c5ed9d0ba0b818b094913c98ed26fb29d` (`dirty=false`),
  build date `2026-12-23T00:00:00Z`, Core v2.14.1.
- Two clean builds produced identical manifests/tars (`reproducibility.log`):
  v1 manifest `cd8ae874...`, tar `ba6aea03...`; v2 manifest `0c0d34ef...`,
  tar `f977d416...`.
- Disposable campaign public key SHA-256:
  `7a2f7b2a088da08b45f3d0e28c793cf4b7c687a8e3c60222247b7a9f19c8b03f`.
  Private key remained outside the repository/evidence and was not logged.
- Offline verification, tamper/unsigned/wrong-key rejection and offline
  install/upgrade/rollback/uninstall tests passed on the four distro matrix
  environments (see `research/m13-signing-provenance-report.md` and
  `research/m13-evidence/final-verification/`).
- Final owner-signed artifacts must be rebuilt from the final committed tree
  using the same procedure; exact final hashes go in the owner ceremony record.

## 6. 1.0.0-m13.5 campaign release note

The `1.0.0-m13.5` release candidate (wizard-TLS upgrade health-probe fix on the
m13.4 Salamander obfs + firewall-fix baseline, schema 12) was built from the
clean release-preparation commit using the disposable campaign key and includes
standalone + agent channels. It was published as a **campaign-signed GitHub
pre-release**; production key ceremony/trust-root distribution remains
owner-controlled and this pre-release does not replace it. The earlier
`1.0.0-m13.4` pre-release remains available; `1.0.0-m13.5` supersedes it for
upgrades on wizard-TLS installations.

## 7. 1.0.0-m13.6 campaign release note

The `1.0.0-m13.6` release candidate adds complete native client subscription
formats (`xray`, `singbox-full`, `mihomo`, schema 13), full server/client
Salamander + Gecko / BBR-profile / Brutal bandwidth parity, Web Panel
management for signed Agent updates, notification channels and remote node
backups, and the master-key rotation completeness fix. It was built
reproducibly from a clean commit with the existing campaign Ed25519 key and
published as a GitHub pre-release. The production signing-key ceremony remains
an owner-controlled step.
## 8. 1.0.0-m13.7 campaign release note

The `1.0.0-m13.7` candidate supersedes `1.0.0-m13.6` with a migration metadata consistency fix (persisted installation schema/product version synchronized on upgrade and `/api/v1/system/info` reporting live schema). All m13.6 native subscription, Hysteria feature parity, Web Panel and reliability changes are preserved. Built reproducibly from a clean commit with the campaign Ed25519 key and published as a GitHub pre-release.