# Repository-owned ILS project manifests

ILS supports a small repository-owned manifest at `.ils/project.json` so a project can declare its release lanes without storing machine-local state in Git.

## Boundary

The project repository owns:

- project ID and display name;
- expected source branch;
- Release Profile IDs and lanes;
- platform / architecture / channel / variant;
- project-side build entry commands;
- `ils-result-v1` contract selection.

ILS remains the owner of:

- absolute local checkout path;
- admin token;
- App Store Connect private key configuration;
- Apple Developer Team selection when a manifest marks an iOS profile with `requires_apple_team`;
- build jobs, releases, device registry and OTA Gateway state.

Do not commit API keys, admin tokens, local absolute paths or Apple private-key paths into `.ils/project.json`.

## Example

```json
{
  "schema_version": 1,
  "id": "demo",
  "name": "Demo",
  "branch": "main",
  "profiles": [
    {
      "id": "macos-test",
      "name": "Demo · macOS Test",
      "platform": "macos",
      "architecture": "arm64",
      "channel": "dev",
      "variant": "default",
      "lane": "macos-test",
      "result_contract": "ils-result-v1",
      "build_command": "bash scripts/ils-build-macos.sh"
    },
    {
      "id": "ios-adhoc",
      "name": "Demo · iOS Ad Hoc",
      "platform": "ios",
      "architecture": "arm64",
      "channel": "dev",
      "variant": "default",
      "lane": "ios-adhoc",
      "result_contract": "ils-result-v1",
      "requires_apple_team": true,
      "build_command": "bash scripts/ils-build-ios.sh --adhoc"
    }
  ]
}
```

`requires_apple_team` is manifest metadata consumed by the importer. It is not sent to the Release Profile API. The importer injects the Team ID supplied on the local command line.

## Import

Run ILS first, then from the `ioant-localservice` checkout:

```bash
python3 scripts/import-ils-project.py \
  --project-dir /absolute/path/to/project \
  --apple-team 64RS366WKG
```

For a project with no iOS lanes, omit `--apple-team`.

The importer is idempotent for existing project IDs and Release Profile IDs: it keeps the existing project record, refreshes the local build-source association, and writes the declared profiles by ID.

Use `--dry-run` to validate a manifest without changing ILS:

```bash
python3 scripts/import-ils-project.py \
  --project-dir /absolute/path/to/project \
  --apple-team 64RS366WKG \
  --dry-run
```

The default ILS origin is `http://127.0.0.1:8787`, and the default token file is `<ioant-localservice>/.localservice/admin-token`.

## Standard project entrypoints

Prefer these repository-owned names when the platform exists:

```text
scripts/ils-build-macos.sh
scripts/ils-build-ios.sh
```

They must not install or launch the built application. They build, sign/export/package, validate the real distributable, and write `ILS_OUTPUT_DIR/ils-result.json`.

For iOS Release builds, use an iPhoneOS-only archive target (`-sdk iphoneos`, `generic/platform=iOS`, `SDKROOT=iphoneos`) rather than a Simulator target.

## Public OTA Gateway is service-level, not a project Profile

The repository-owned `.ils/project.json` controls product build lanes only. It must **never** embed the OTA Gateway's Lightsail SSH key/IP, public enrollment token, private signing materials, host-specific directories or release files. Those belong to the local ILS `.localservice/ota-gateway.json`, protected token file and existing Lightsail service installation. As of 2026-10-30 `ota.ioant.com` points to Lightsail `13.213.140.184`, while ILS itself stays on the Mac; consult `ADHOC_OTA_GATEWAY.md` for the read-only plan and remaining OTA business verification. Do not reimport profiles or rerun server provisioning solely to correct the public OTA address.

## Current project manifests

As of 2026-10-19:

- ChatDock: macOS Test, iOS Ad Hoc, iOS TestFlight.
- WinCat: macOS Internal Test only. The ILS lane does **not** invoke the separate CrossOver/WineCX compatibility package script.
- Ioant Workbench (IWB): macOS Test, iOS Ad Hoc, iOS TestFlight.
- Free Master (`hedydev/ioant-freemaster`): Apple Development-signed `macos-test` only, via `.ils/project.json` + `scripts/ils-build-macos.sh`. The DMG is created without a Finder mount. Real Mac build still needs acceptance; see the Free Master repository's `docs/ILS_MACOS_INTERNAL_TEST.md`.
- ioant-Clip (`hedydev/ioant-Clip`): registered on the Mac-local ILS under ID `ioant-clip` (2026-11-30) with `macos-test`, `ios-simulator`, and `ios-adhoc` profiles. The repository uses extension-enabled XcodeGen packaging, Apple Development DMG and signed registered-device IPA; see Clip `docs/ILS-BUILD.md`. Offline contract checks and the importer passed, but physical IPA/DMG acceptance and Production CloudKit/TestFlight release gates remain pending.
- Sowhat remains the first end-to-end validated reference integration; its existing local profiles continue to work independently of this importer.


## Optional signing requirements (read-only preflight)

Add the top-level signing_requirements array, keyed by the existing Release
Profile ID. For this stage only ios-appstore, ios-testflight and macos-appstore
lanes are accepted. The project owns the exact Target list, explicit Bundle IDs,
Apple Capability types and resolved literal provisioning entitlement requirements.
For example (fragment, not a complete manifest):

```json
{
  "signing_requirements": [
    {
      "profile_id": "ios-appstore",
      "profile_type": "IOS_APP_STORE",
      "targets": [
        {
          "target": "MainApp",
          "bundle_id": "com.example.app",
          "capabilities": ["ICLOUD", "APP_GROUPS"],
          "entitlements": {
            "com.apple.developer.icloud-container-identifiers": ["iCloud.com.example.app"],
            "com.apple.security.application-groups": ["group.com.example.app"],
            "com.apple.developer.icloud-container-environment": "Production",
            "get-task-allow": false
          }
        }
      ]
    }
  ]
}
```

List each extension explicitly. Arrays require literal string membership; booleans
and strings must match; no wildcard expansion, unresolved Xcode variables,
nested objects or secret values. Use empty capabilities and entitlements only
when no additional provisioning-managed requirements are needed. This is an
opt-in, read-only declaration; old manifests continue building unchanged when no requirement applies. For declared App Store/TestFlight profiles ILS runs this check before the project build script and stops on missing or unverified requirements. Store candidates check the chosen local signing identity. Prepare missing profiles explicitly in Apple Developer before retrying.
ILS checks live Apple capabilities, eligible cloud Profiles and local signing
identity matches, reads CMS Entitlements, compares exact declared values, and
checks for local profile UUID. A pass is not a signed archive verification,
not full entitlement coverage, not a check of actual CloudKit deployment or
Apple capability setting associations. Local-only Xcode profiles and legacy
App ID prefixes are conservatively unverified. No script execution, project
file mutation or Apple asset write is performed. 

The sole wildcard exception in provisioning entitlement coverage is Apple's scalar `*` for `com.apple.developer.icloud-services` when the declared requirement is exactly `["CloudKit"]`. All other fields remain literal; the signed app must claim concrete services.
