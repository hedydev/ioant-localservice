package service

import (
	"context"
	"fmt"
	"strings"
)

// Store candidates are signed export-only artifacts. They are not local
// Releases, OTA packages, or App Store Connect submissions.
func isStoreCandidateLane(lane string) bool {
	return lane == "macos-appstore" || lane == "ios-appstore"
}

func normalizeProfileEnvironment(p ReleaseProfile) (ReleaseProfile, error) {
	p.Environment = strings.TrimSpace(p.Environment)
	switch p.Environment {
	case "", "Development", "Production":
	default:
		return p, fmt.Errorf("运行环境必须为 Development、Production 或未指定")
	}
	if p.Environment != "" && p.ResultContract != "ils-result-v1" {
		return p, fmt.Errorf("显式运行环境必须使用 ils-result-v1")
	}
	if isStoreCandidateLane(p.Lane) {
		if p.Environment != "Production" || p.ResultContract != "ils-result-v1" {
			return p, fmt.Errorf("App Store 候选包必须使用 Production 和 ils-result-v1")
		}
		if p.PackageCommand != "" {
			return p, fmt.Errorf("App Store 候选包只允许一个构建脚本入口")
		}
	}
	if p.Environment == "Development" && p.Lane == "ios-testflight" {
		return p, fmt.Errorf("TestFlight 不支持 Development 云环境")
	}
	if p.Environment == "Production" && (p.Lane == "macos-test" || p.Lane == "ios-simulator") {
		return p, fmt.Errorf("Internal Test 不支持 Production 运行环境")
	}
	return p, nil
}

// The environment is opt-in for legacy profiles. When explicitly configured,
// the project's result must attest the same environment.
func validateResultEnvironment(p ReleaseProfile, result BuildResult) error {
	if p.Environment != "" && result.Environment != p.Environment {
		return fmt.Errorf("ils-result.json environment 与 Profile 不一致")
	}
	return nil
}

func selectStoreCandidateSigning(identities []codeSigningIdentity, team, platform string) (codeSigningIdentity, error) {
	if !appleTeamIDRE.MatchString(team) {
		return codeSigningIdentity{}, fmt.Errorf("App Store 候选包必须明确选择 Apple Team")
	}
	for _, identity := range identities {
		if identity.TeamID != team {
			continue
		}
		if strings.HasPrefix(identity.Identity, "Apple Distribution:") ||
			(platform == "macos" && strings.HasPrefix(identity.Identity, "3rd Party Mac Developer Application:")) {
			return identity, nil
		}
	}
	return codeSigningIdentity{}, fmt.Errorf("Team %s 未找到有效 App Store 应用发行签名身份", team)
}

func resolveStoreCandidateSigning(ctx context.Context, profile ReleaseProfile) (codeSigningIdentity, error) {
	identities, err := loadCodeSigningIdentities(ctx)
	if err != nil {
		return codeSigningIdentity{}, err
	}
	return selectStoreCandidateSigning(identities, profile.AppleTeamID, profile.Platform)
}

// Strip orchestrator and inherited upload credentials from the environment
// supplied to candidate scripts. These trusted local scripts are not sandboxed.
func storeCandidateEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		if key == "ILS_TOKEN_FILE" || key == "LOCALSERVICE_TOKEN_FILE" ||
			key == "ILS_PUBLISH_MODE" || key == "ILS_APPLE_SIGNING_IDENTITY" || strings.HasPrefix(key, "ILS_ASC_") {
			continue
		}
		out = append(out, item)
	}
	return append(out, "ILS_PUBLISH_MODE=artifact-only")
}
