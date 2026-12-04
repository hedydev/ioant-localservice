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
