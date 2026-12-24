# ILS Release Profiles

ILS Release Profiles let ILS orchestrate builds from an existing local Git checkout while keeping machine-specific configuration in ILS rather than the business repository.

## Preferred Apple build contract

New Apple projects should expose package/submission-only entrypoints:

```text
scripts/ils-build-macos.sh
scripts/ils-build-ios.sh
```

The preferred Release Profile uses:

```json
{
  "result_contract": "ils-result-v1"
}
```

The project script writes its machine-readable outcome to:

```text
$ILS_OUTPUT_DIR/ils-result.json
```

ILS owns source snapshots, task state, local artifact publication, logs and TestFlight submission feedback. The project script owns compile/sign/archive/export/package validation. It must not switch/stash/reset/clean/commit/push Git, install or launch the app, read the ILS administrator token, or call the ILS publication API.

The reusable cross-project rules live in Hero Skills `standards/apple-release-build-contract.md`.

## Ownership

Profiles are stored under:

```text
.localservice/release-profiles/<project>/<profile>.json
```

Creating, editing, running or deleting a profile does not rewrite tracked configuration in the linked business repository. For Expo / React Native iOS builds, ILS may repair a stale `ios/.xcode.env.local` only when that file is both untracked and ignored by Git; tracked or visible worktree files are never rewritten automatically.

## Current local checkout model

ILS builds the checkout exactly as it exists when the Build Job starts.

Before every build ILS records:

- current branch (or detached state);
- exact `HEAD`;
- dirty/clean state;
- upstream, when configured;
- remote URL, when configured;
- Profile build type.

A dirty worktree or non-`main` branch is valid build input. ILS does **not** run `git pull`, switch branches, stash, reset, clean, rebase, commit, or otherwise rewrite source state. The recorded source snapshot is shown with the Build Job so the artifact can be traced back to the exact local checkout that produced it.

## Profile fields

| Field | Meaning |
| --- | --- |
| `id` | Stable lowercase profile ID |
| `name` | Display name |
| `platform` | `ios` or `macos` |
| `architecture` | `arm64`, `x86_64`, or `universal`; iOS must be arm64 |
| `channel` | `dev`, `beta`, or `stable` |
| `variant` | Stable package identity |
| `lane` | `ios-adhoc`, `ios-testflight`, `ios-simulator`, `macos-test`, `macos-release`, `macos-appstore`, or `ios-appstore` |
| `environment` | Optional `Development` / `Production`. Empty preserves existing project behavior. Explicit environment requires `ils-result-v1` and matching result metadata. |
| `result_contract` | Preferred: `ils-result-v1`; empty keeps legacy artifact-field behavior |
| `apple_team_id` | Optional 10-character Apple Team ID. ILS exposes detected local signing teams in the Profile UI and exports the selected value as `ILS_APPLE_TEAM_ID`. Required by the UI when multiple signing teams are detected for an iOS profile. |
| `testflight_url` | Optional fallback Apple TestFlight invitation URL. Valid only for `ios-testflight`. When App Store Connect exposes an enabled Beta Group public link, that API-derived link takes priority. |
| `testflight_group_name` | Optional exact TestFlight Group name for automatic distribution after Apple finishes processing the Build Upload. |
| `testflight_group_type` | `internal` or `external`; defaults to `internal` when a group name is configured. |
| `testflight_create_group` | When true, create the named TestFlight Group if it does not exist. |
| `testflight_submit_beta_review` | External groups only. Explicitly submit the processed Build for Beta App Review after group assignment. |
| `build_command` | Shell command executed from the linked project directory |
| `package_command` | Optional second command |
| `artifact` | Legacy mode only: relative artifact path/glob or path under `$ILS_OUTPUT_DIR` |
| `version_command` | Legacy macOS mode only |
| `build_number_command` | Legacy macOS mode only |
| `notes` | Default ILS release notes |

`build_type` is local ILS Profile metadata rather than part of the portable Release Profile JSON. Supported values are `native`, `expo`, `hybrid-web-native`, and `tauri`. The UI label for `expo` is **Expo / React Native**.

TestFlight and Simulator profiles use `ils-result-v1`.

## Standard execution environment

ILS exports the existing compatibility variables plus these preferred values:

```text
ILS_URL
ILS_TOKEN_FILE
ILS_ROOT
ILS_PROJECT_ID
ILS_JOB_ID
ILS_OUTPUT_DIR
ILS_GIT_COMMIT
ILS_GIT_BRANCH
ILS_GIT_DIRTY
ILS_GIT_UPSTREAM
ILS_GIT_REMOTE
ILS_BUILD_TYPE
ILS_PLATFORM
ILS_CHANNEL
ILS_ARCHITECTURE
ILS_VARIANT
ILS_LANE
ILS_APPLE_TEAM_ID   # only when selected in the Release Profile
ILS_ASC_KEY_ID       # TestFlight only, when a Team API Key is configured
ILS_ASC_KEY_PATH     # TestFlight only, Team API Key local .p8 path
ILS_ASC_ISSUER_ID    # Team API Key issuer
```

For an `expo` + `ios` Profile, after the Node preflight succeeds ILS also exports:

```text
NODE_BINARY
ILS_NODE_BINARY
```

Both point to the Node executable resolved on the current Mac before the project build command starts.

For Expo / React Native iOS Profiles, ILS also places the validated Node directory first in the Build Job `PATH` and launches the project Profile with a non-login Bash shell (`bash -c` instead of `bash -lc`). Login startup files may silently reorder `PATH` and select a different Homebrew Node than the one that passed the preflight; `NODE_BINARY` alone cannot protect project scripts that invoke plain `node`. This preserves a consistent Node for the top-level script, npm, Expo, and subprocesses. Non-Expo Profiles retain their existing login-shell execution model. On macOS, a Node binary can have executable permissions but still fail to load due to a missing linked Homebrew dylib; the preflight requires a successfully executed `node --version`, not just an executable path.

The standard project script must place final release evidence beneath `ILS_OUTPUT_DIR`. Large compiler/package caches may remain in the project's configured development cache.

## Expo / React Native iOS Node preflight

For every Profile with `platform=ios` and `build_type=expo`, including `ios-simulator`, ILS performs a portable Node/Xcode environment check before invoking the project's build command.

The preflight:

1. resolves a currently executable `node` from the Build Job environment, with standard Homebrew locations as a fallback;
2. executes `node --version` and logs the resolved binary and version;
3. scans project iOS directories for `.xcode.env` and `.xcode.env.local`, while skipping generated trees such as `node_modules`, `Pods`, `build`, `dist`, and `.git`;
4. detects literal absolute `NODE_BINARY` assignments that no longer point to an executable file;
5. exports the current Node as `NODE_BINARY` and `ILS_NODE_BINARY` for the project command.

A stale `.xcode.env.local` is auto-repaired only when all of the following are true:

- it contains one simple literal `NODE_BINARY` assignment;
- the file is not tracked by Git;
- the file is ignored by Git.

This covers the common machine-local React Native file left behind after moving a checkout to a different Mac or changing Node managers. The repair preserves the rest of the file and its permissions.

If the stale value is in `.xcode.env`, in a tracked `.xcode.env.local`, or in an unignored local file, ILS stops during `preflight` and reports the exact file, obsolete Node path, and currently resolved Node. It does not rewrite tracked or user-visible source configuration automatically.

Example log evidence:

```text
ILS iOS Node preflight
Node: /opt/homebrew/bin/node
Node version: v22.x.x
Auto-repaired ignored local Xcode Node env: apps/mobile/ios/.xcode.env.local
ILS iOS Node preflight succeeded: Node v22.x.x · /opt/homebrew/bin/node
```

This is intentionally an ILS-level check rather than an IWB/Sowhat/ChatDock-specific workaround, so moving the same Expo / React Native checkout between Macs fails fast—or repairs safe machine-local state—before Xcode spends minutes archiving.

## Structured task progress

Project scripts may emit a line beginning with `ILS_EVENT ` followed by one JSON object:

```text
ILS_EVENT {"stage":"archive","state":"started","message":"Creating Release archive"}
ILS_EVENT {"stage":"upload","state":"started","message":"Uploading to App Store Connect"}
ILS_EVENT {"stage":"upload","state":"succeeded"}
ILS_EVENT {"stage":"submitted","state":"succeeded","message":"Upload accepted"}
```

ILS stores the latest valid stage/state/message on the build job and the management page refreshes it with the live log.

A numeric `progress` field from 0 to 100 is accepted only when the project tool has real progress evidence. Project scripts must not fabricate percentages from elapsed time.

## ils-result-v1: local artifact

Example Ad Hoc result:

```json
{
  "schema_version": 1,
  "lane": "ios-adhoc",
  "status": "succeeded",
  "platform": "ios",
  "artifact": "/absolute/path/under/ILS_OUTPUT_DIR/App.ipa",
  "version": "1.2.0",
  "build": "123",
  "architecture": "arm64",
  "bundle_id": "com.example.app",
  "distribution": "release-testing",
  "sha256": "..."
}
```

ILS verifies:

- profile platform/architecture/lane matches the result;
- version is valid SemVer and build is a positive integer;
- artifact resolves to a regular file **inside** `ILS_OUTPUT_DIR`;
- extension matches the platform;
- provided SHA-256 matches the file;
- for iOS, IPA version/build/Bundle ID match the result.

After validation ILS invokes its own immutable release publication path. The project script does not call `push.sh`.

## ils-result-v1: TestFlight

Example:

```json
{
  "schema_version": 1,
  "lane": "ios-testflight",
  "status": "submitted",
  "platform": "ios",
  "version": "1.2.0",
  "build": "123",
  "architecture": "arm64",
  "bundle_id": "com.example.app",
  "distribution": "app-store-connect",
  "archive": "/absolute/job/output/App.xcarchive",
  "submission_result": "upload-succeeded"
}
```

For this lane ILS requires an explicit successful App Store Connect submission result. It does **not** create a fake IPA artifact, but it does create a normal ILS Release metadata record with `delivery=testflight`. That release participates in the same Overview, Release History, iOS release list, filters and counts as Ad Hoc/macOS releases.

The TestFlight Release starts at **submitted to App Store Connect**. This is intentionally different from “TestFlight available”. When App Store Connect API access is configured, ILS first resolves the matching **Build Upload** by `bundle_id + marketing version + build number` and mirrors its `AWAITING_UPLOAD / PROCESSING / FAILED / COMPLETE` state. Only after Apple reports `COMPLETE` does ILS continue through the normal Build, Build Beta Detail, Group/public-link and optional distribution-automation stages. Without API access, the release remains submitted rather than inventing later states.

If Apple exposes an enabled Beta Group public link, ILS stores it separately as `testflight.public_link` and uses it as the release action. The optional Release Profile `testflight_url` is retained as `testflight.fallback_url`. On every successful Apple refresh, the effective `open_url` is recalculated as public link → profile fallback → empty, so a disabled Apple public link cannot remain stale in ILS.

## Recommended profiles

iOS Ad Hoc:

```json
{
  "id": "ios-adhoc",
  "name": "iOS Ad Hoc",
  "platform": "ios",
  "architecture": "arm64",
  "channel": "dev",
  "variant": "default",
  "lane": "ios-adhoc",
  "result_contract": "ils-result-v1",
  "build_command": "bash scripts/ils-build-ios.sh --adhoc"
}
```

iOS TestFlight:

```json
{
  "id": "ios-testflight",
  "name": "iOS TestFlight",
  "platform": "ios",
  "architecture": "arm64",
  "channel": "beta",
  "variant": "default",
  "lane": "ios-testflight",
  "result_contract": "ils-result-v1",
  "apple_team_id": "YOURTEAMID",
  "testflight_group_name": "Internal Test Group",
  "testflight_group_type": "internal",
  "testflight_create_group": true,
  "build_command": "bash scripts/ils-build-ios.sh --testflight"
}
```

macOS internal distribution:

```json
{
  "id": "macos-test",
  "name": "macOS Test DMG",
  "platform": "macos",
  "architecture": "arm64",
  "channel": "dev",
  "variant": "desktop-dmg",
  "lane": "macos-test",
  "result_contract": "ils-result-v1",
  "build_command": "bash scripts/ils-build-macos.sh --test"
}
```

macOS public direct distribution:

```json
{
  "id": "macos-release",
  "name": "macOS Release DMG",
  "platform": "macos",
  "architecture": "arm64",
  "channel": "stable",
  "variant": "desktop-dmg",
  "lane": "macos-release",
  "result_contract": "ils-result-v1",
  "build_command": "bash scripts/ils-build-macos.sh --release"
}
```

## Legacy compatibility

Profiles with empty `result_contract` continue using the older `artifact` field and, for macOS, `version_command` / `build_number_command`.

Project-owned `release*.sh` scripts that self-publish also remain available as a compatibility runner. New Apple integrations should prefer Release Profiles plus `ils-result-v1`.

## Unified release model

ILS treats distribution method as Release metadata rather than a separate product area.

```text
Release
├─ delivery=artifact
│  ├─ Ad Hoc IPA → install / download
│  └─ macOS DMG/PKG/ZIP → download
└─ delivery=testflight
   └─ TestFlight → open_url
```

A TestFlight Release has version, build, platform, architecture, channel, variant, bundle ID, App Icon, status and optional TestFlight URL, but it has no local artifact filename/SHA/download URL. This preserves the Apple Release Build Contract rule that App Store Connect upload success must never be represented as a locally downloadable IPA.

## App Store Connect status sync

ILS can keep TestFlight Release status synchronized through the official App Store Connect API. Configure the connection from the iOS Release page using:

- API Key ID;
- Issuer ID for a Team API Key, or leave it blank for an Individual API Key;
- the absolute path to the downloaded `.p8` private key on the ILS Mac.

ILS stores the identifiers and local path in its own protected data directory. It never stores the private-key contents in project configuration or Git and never returns the key contents to the browser. A Team API Key is also exposed to a TestFlight project script through `ILS_ASC_KEY_ID`, `ILS_ASC_KEY_PATH`, and `ILS_ASC_ISSUER_ID` because xcodebuild distribution authentication requires the issuer. An Individual API Key is used for App Store Connect status queries only; the project upload continues to use the Apple account already signed into Xcode.

The status resolver reads Build Upload first, then the App Store Connect Build, Build Beta Detail, and Beta Group/public-link state. A configured target Group can be created/resolved and associated automatically after the Build is valid. External Beta App Review submission is opt-in rather than implicit. ILS rate-limits background refreshes and also provides an explicit **Refresh Release Status** action.

See [APP_STORE_CONNECT.md](APP_STORE_CONNECT.md) for configuration and status semantics.


## Export-only App Store candidates (2026-12-01)

The `macos-appstore` and `ios-appstore` lanes are Production-only, administrator-triggered **candidate exports**, not App Store submissions or local Releases. They require an explicit Apple Team, an available matching distribution application signing identity, and a single project-owned build entrypoint using `ils-result-v1`. The runner exports `ILS_ENVIRONMENT=Production`, the selected signing identity and `ILS_PUBLISH_MODE=artifact-only`, without providing ILS token-file or ASC upload environment variables. Trusted project scripts still run locally, not in an OS security sandbox.

Expected result: `status=succeeded`, `distribution=app-store-connect`, `environment=Production`, matching lane/platform/architecture, real version/build/bundle ID, SHA-256 and a PKG (macOS) or IPA (iOS) within the job output. No submission_result. ILS verifies the contract and file integrity, including iOS package identity, not the project's actual distribution signature/entitlements; project-specific validation remains mandatory. The runner finishes before publication, does not invoke push.sh or TestFlight upload, and excludes candidates from public download/history. Administrators see the local artifact path in Build Jobs. Existing anonymous Release/Internal Test downloads are unchanged.

Old profiles with omitted environment continue to work. Explicit Development TestFlight and Production Internal Test are rejected. Profile environment metadata is not a substitute for Xcode configuration, signed entitlements, CloudKit schema readiness, or app runtime isolation. No Clip store profiles are registered by this stage: product build/export scripts and sandbox/extension acceptance must be completed first. Existing ILS App Store Connect/TestFlight automation is not changed. Validation: `bash scripts/validate-store-candidate.sh`. Do not submit or install candidate packages during this regression.

### Local Ad Hoc rebuild numbering
For an iOS Ad Hoc profile using `ils-result-v1`, ILS assigns a build number equal to the greater of the current Git commit count and the highest previously published local iOS artifact build for the project plus one. This prevents a rebuilt binary from conflicting with an immutable existing upload. The profile script must use `ILS_BUILD_NUMBER` as its build-number override and report the actual signed build in `ils-result.json`; a result below the reserved number is rejected prior to publication. TestFlight/App Store lanes are unchanged. Old build artifacts and user Git worktrees are never overwritten.
