#!/usr/bin/env python3
"""Read-only audit of the live Clip iOS build -> Release -> OTA install path.

Reads only ILS HTTP APIs and the local admin token file. Never prints the token,
UDIDs, local artifact paths, private config, or build logs. Performs no writes.
"""
import json
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
BASE = "http://127.0.0.1:8787"
PROJECT = "ioant-clip"
TOKEN_FILE = ROOT / ".localservice" / "admin-token"


def get(path, token=None):
    headers = {"Accept": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    request = urllib.request.Request(BASE + path, headers=headers)
    try:
        with urllib.request.urlopen(request, timeout=12) as response:
            return response.status, json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        return exc.code, None


def basename(value):
    if not isinstance(value, str) or not value:
        return ""
    return Path(value).name


def install_summary(value):
    if not isinstance(value, str) or not value:
        return {"available": False}
    parsed = urllib.parse.urlsplit(value)
    manifest = urllib.parse.parse_qs(parsed.query).get("url", [""])[0]
    manifest_parsed = urllib.parse.urlsplit(manifest) if manifest else None
    return {
        "available": True,
        "scheme": parsed.scheme,
        "manifest_scheme": manifest_parsed.scheme if manifest_parsed else "",
        "manifest_host": manifest_parsed.netloc if manifest_parsed else "",
    }


def main():
    health_status, health = get("/api/health")
    projects_status, projects = get("/api/projects")
    if health_status != 200 or projects_status != 200:
        raise SystemExit("ILS public API unavailable: health=%s projects=%s" %
                         (health_status, projects_status))
    if not any(p.get("id") == PROJECT for p in projects):
        raise SystemExit("ILS project ioant-clip is not registered")

    releases_status, releases = get("/api/projects/" + PROJECT + "/releases")
    internal_status, internal = get("/api/projects/" + PROJECT + "/internal-test-records")
    if releases_status != 200 or internal_status != 200:
        raise SystemExit("Clip public history unavailable: releases=%s internal=%s" %
                         (releases_status, internal_status))

    releases = sorted(releases, key=lambda x: x.get("created_at", ""), reverse=True)
    release_map = {r.get("id"): r for r in releases if r.get("id")}
    ios_releases = [r for r in releases if r.get("platform") == "ios"]
    ios_internal = [r for r in internal if r.get("platform") == "ios"]

    token = TOKEN_FILE.read_text(encoding="utf-8").strip() if TOKEN_FILE.is_file() else ""
    admin_state = "available" if token else "missing"
    builds = []
    profiles = []
    builds_status = profiles_status = None
    if token:
        builds_status, raw_builds = get("/api/projects/" + PROJECT + "/builds", token)
        profiles_status, raw_profiles = get("/api/projects/" + PROJECT + "/release-profiles", token)
        if builds_status == 200:
            for job in sorted(raw_builds, key=lambda x: x.get("created_at", ""), reverse=True)[:12]:
                result = job.get("result") or {}
                lane = job.get("lane") or result.get("lane") or job.get("profile_id") or ""
                linked = []
                for release_id in job.get("release_ids") or []:
                    release = release_map.get(release_id)
                    if release:
                        linked.append({
                            "version": release.get("version"),
                            "build": release.get("build"),
                            "delivery": release.get("delivery"),
                            "install": install_summary(release.get("install_url")),
                            "ota_status": (release.get("ota") or {}).get("status"),
                        })
                builds.append({
                    "id": job.get("id"),
                    "created_at": job.get("created_at"),
                    "status": job.get("status"),
                    "profile_id": job.get("profile_id"),
                    "lane": lane,
                    "stage": job.get("stage"),
                    "error": (job.get("error") or "")[:220],
                    "version": result.get("version"),
                    "build": result.get("build"),
                    "artifact_name": basename(result.get("artifact")),
                    "release_ids_count": len(job.get("release_ids") or []),
                    "linked_releases": linked,
                })
        if profiles_status == 200:
            for profile in raw_profiles:
                if profile.get("platform") == "ios":
                    profiles.append({
                        "id": profile.get("id"),
                        "name": profile.get("name"),
                        "lane": profile.get("lane"),
                        "platform": profile.get("platform"),
                        "result_contract": profile.get("result_contract"),
                    })

    print(json.dumps({
        "project": PROJECT,
        "health": health.get("status") if isinstance(health, dict) else None,
        "admin_api": admin_state,
        "builds_api_status": builds_status,
        "profiles_api_status": profiles_status,
        "ios_profiles": profiles,
        "recent_builds": builds,
        "recent_ios_releases": [{
            "id": r.get("id"),
            "version": r.get("version"),
            "build": r.get("build"),
            "delivery": r.get("delivery"),
            "profile_type": (r.get("ios") or {}).get("profile_type"),
            "install": install_summary(r.get("install_url")),
            "download_available": bool(r.get("download_url")),
            "ota_status": (r.get("ota") or {}).get("status"),
            "created_at": r.get("created_at"),
        } for r in ios_releases[:8]],
        "recent_ios_internal_tests": [{
            "id": r.get("id"),
            "version": r.get("version"),
            "build": r.get("build"),
            "lane": r.get("lane"),
            "created_at": r.get("created_at"),
            "download_available": bool(r.get("download_url")),
        } for r in ios_internal[:8]],
    }, ensure_ascii=False, indent=2), flush=True)


if __name__ == "__main__":
    main()
