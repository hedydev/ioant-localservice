# Apple signing asset management

Stage 1: administrator-only read-only inventory in the global Apple Developer page.
GET /api/apple-signing/inventory requires the current Team API Key and existing
Apple Team binding. Individual keys are rejected without calling Provisioning.
The three Apple collections are paginated with a bounded same-origin/path rule,
and independent errors are reported as incomplete, never as empty inventory.
Cloud certificate DER is decoded locally and compared by exact SHA-1 fingerprint,
certificate Team and validity to macOS security find-identity (valid code-signing
identities with private keys). No DER, profile blob, private key or device UDID
is returned by this API. Profile certificate matching is informational only;
not proof of installed provisioning, entitlements, device eligibility or package
signing. Installer certificate matching, local profile inspection, capability
inspection, explicit create/download/install and build preflight are later stages.
No Apple resource is mutated by stage 1. The existing ASC JWT and Team binding
are reused; read permission does not imply write permission.

Validation: scripts/validate-signing-inventory.sh and
scripts/audit-signing-inventory.py (live read-only, after restart).
Apple reference: https://developer.apple.com/documentation/appstoreconnectapi/profiles

Stage 2: local Xcode profile inventory, explicit existing-profile install, and App Store preparation. The scan reads both modern and legacy directories, compares CMS UUID/Team/expiry and reports incomplete scans. Installation downloads the existing ACTIVE profile, checks CMS UUID/Team/expiry against the selected team, and exclusively publishes to Xcode 16+ using the appropriate filename extension. No overwrite of different contents. 
POST /api/apple-signing/profiles/{profile}/install accepts team_id. POST /api/apple-signing/profiles/prepare requires team_id, bundle_resource_id, certificate_id, profile_type (IOS_APP_STORE or MAC_APP_STORE), confirm_create=true. It refreshes Apple inventory, checks the explicit Bundle ID/platform and a valid distribution certificate with matching local private key, reuses an ACTIVE unexpired matching profile, otherwise makes one Apple POST. Cloud creation and local installation outcomes are distinct; uncertain create responses require inventory refresh before another attempt. No auto revocation, profile deletion, certificate creation, capability changes, or device enrollment. Entitlement/build preflight and multi-target batch operations remain separate. Official Xcode 16 release notes: https://developer.apple.com/documentation/xcode-release-notes/xcode-16-release-notes

Stage 3: administrator-only mixed-platform batch App Store preparation, 1–10 distinct Target/type pairs. POST /api/apple-signing/profile-batch/plan takes team_id and items (bundle_resource_id, certificate_id, profile_type). It is read-only. POST /api/apple-signing/profile-batch/apply requires the same items, confirm=true and plan_digest returned by preview. Fresh inventory must match the plan; each create is checked again, and operations are serialized. A failure stops remaining rows, preserving completed and confirmed cloud-created/local-install-failed outcomes. Re-query after uncertain responses; no automatic retries of Apple POST. Batch supports existing explicit Bundle IDs only; no capabilities, device, or certificate mutation. This is not transactional rollback.

Stage 4: read-only Bundle ID Capabilities lookup and project-declared App Store/TestFlight signing requirements checks, documented in PROJECT_MANIFEST.md. Exact literal entitlement coverage, local UUID presence, and cloud capability membership are separate evidence. No automatic capability changes or build gate yet. Apple API: https://developer.apple.com/documentation/appstoreconnectapi/get-v1-bundleids-_id_-bundleidcapabilities

Stage 5: explicitly declared App Store/TestFlight release profiles now run the read-only signing gate within the build job preflight, before the project build script and portable Node preparation. A missing declaration is logged as skipped (legacy compatibility). Invalid declarations or failed/unverified target checks stop that build. For store candidate exports, preflight restricts cloud certificate matching to the exact local signing identity supplied to the script. This is not automatic Apple mutation or actual archive validation. Capability relationship queries omit unsupported limit. Existing preparation actions remain explicitly confirmed.

Stage 6A: GET /api/projects/{project}/signing-preparation/{profile} produces a read-only project-specific plan, ready/install/create/blocked, using the selected distribution identity. Creation is only suggested for a declared Target with capabilities verified, no matching cloud profile and unambiguous certificate. Existing entitlement mismatches and unknown relationships block automatic suggestions. Plan digest binds declarations, identity and Apple key. No execution is performed by this endpoint; project-scoped confirmed apply and post-creation entitlement validation remain separate. Cloud absence does not imply absence of locally managed Xcode profiles.

## Certificate API for product automation

POST /api/apple-signing/certificates/prepare (administrator Bearer token)
accepts team_id, certificate_type (DEVELOPMENT, DISTRIBUTION,
MAC_INSTALLER_DISTRIBUTION), confirm_create (default false). With false it
only checks/reuses an exact valid cloud/local certificate, or reports
confirmation_required/recovery_available. With true it reuses first or
creates a local RSA-2048 CSR, exclusively persists the pending private key
under the protected ILS data directory, and sends only CSR to Apple. A pending
request is never automatically re-POSTed; recovery matches the actual public
key from cloud inventory. On matching Team/type/key/validity, imports the
identity to the current user's login keychain and verifies its fingerprint
before deleting the pending key file. A cloud receipt or import failure does
not imply a usable identity. No revocation, trust-setting change, global ACL
change or key export. For installer certificates checks basic identity policy;
actual productsign still requires separate verification. Keychain prompts,
Apple role/quota and uncertain requests may require manual intervention.
Do not copy pending private key files or include them in logs/backups shared
outside the Mac. A pending request with no matching cloud certificate requires
manual reconciliation, not deletion/retry. Existing Profile APIs remain
POST /api/apple-signing/profiles/prepare and /api/apple-signing/profile-batch/{mode}.
Apple reference: https://developer.apple.com/documentation/appstoreconnectapi/post-v1-certificates

2026-12-04: project entitlement coverage recognizes Apple TN2415's scalar `*` profile authorization only for a concrete singleton `["CloudKit"]` iCloud services declaration. This does not expand other wildcard fields or authorize wildcard signed app entitlements. Clip's actual macOS and iOS Store profiles demonstrated this form; exact App Group, container and Production checks remain mandatory.
