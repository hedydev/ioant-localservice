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
