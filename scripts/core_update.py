#!/usr/bin/env python3
"""Smart, fully automatic bundled-core updater for MLZ VPN.

Decision rules (the "smart" part):
- Only official sources, only stable releases (draft/prerelease skipped).
- Patch/minor bumps update automatically; a major bump is held for review
  and reported in Persian instead of being merged blindly.
- Every new artifact is downloaded from the official source and its
  SHA-256 is pinned; where upstream publishes checksums (Xray .dgst,
  Tor sha256sums) the download must match them or the update is refused.
- Nothing here touches the phone: cores stay bundled inside the app and
  a newer core reaches users only with the next signed app release.
- The workflow runs engine + config tests on the result and auto-merges
  only when green; on red the previous healthy pins stay and a Persian
  report issue is filed.

Usage: core_update.py [--apply] [--report report.md]
Without --apply it only checks and reports (no files changed).
"""
import argparse, hashlib, json, os, re, sys, urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
MANIFEST = os.path.join(ROOT, "engine/pkg/cores/core-versions.json")
RELEASE_YML = os.path.join(ROOT, ".github/workflows/release.yml")
CI_YML = os.path.join(ROOT, ".github/workflows/ci-engine.yml")

# env pin -> official asset URL template ({v}=version, {bare}=no leading v)
ASSETS = {
    "sing-box": {
        "SING_BOX_WINDOWS_SHA256": "https://github.com/SagerNet/sing-box/releases/download/v{v}/sing-box-{v}-windows-amd64.zip",
        "SING_BOX_LINUX_SHA256": "https://github.com/SagerNet/sing-box/releases/download/v{v}/sing-box-{v}-linux-amd64.tar.gz",
        "SING_BOX_DARWIN_ARM64_SHA256": "https://github.com/SagerNet/sing-box/releases/download/v{v}/sing-box-{v}-darwin-arm64.tar.gz",
    },
    "xray": {
        "XRAY_LINUX_SHA256": "https://github.com/XTLS/Xray-core/releases/download/{v}/Xray-linux-64.zip",
        "XRAY_MACOS_ARM64_SHA256": "https://github.com/XTLS/Xray-core/releases/download/{v}/Xray-macos-arm64-v8a.zip",
        "XRAY_WINDOWS_SHA256": "https://github.com/XTLS/Xray-core/releases/download/{v}/Xray-windows-64.zip",
        "XRAY_ANDROID_ARM64_SHA256": "https://github.com/XTLS/Xray-core/releases/download/{v}/Xray-android-arm64-v8a.zip",
        "XRAY_ANDROID_AMD64_SHA256": "https://github.com/XTLS/Xray-core/releases/download/{v}/Xray-android-amd64.zip",
    },
    "usque": {
        "USQUE_WINDOWS_SHA256": "https://github.com/Diniboy1123/usque/releases/download/{v}/usque_{bare}_windows_amd64.zip",
        "USQUE_LINUX_SHA256": "https://github.com/Diniboy1123/usque/releases/download/{v}/usque_{bare}_linux_amd64.zip",
        "USQUE_DARWIN_ARM64_SHA256": "https://github.com/Diniboy1123/usque/releases/download/{v}/usque_{bare}_darwin_arm64.zip",
    },
    "byedpi": {
        "BYEDPI_WINDOWS_SHA256": "https://github.com/hufrea/byedpi/releases/download/{v}/byedpi-{short}-x86_64-w64.zip",
        "BYEDPI_LINUX_SHA256": "https://github.com/hufrea/byedpi/releases/download/{v}/byedpi-{short}-x86_64.tar.gz",
    },
    "tor": {
        "TOR_EXPERT_BUNDLE_WINDOWS_SHA256": "https://archive.torproject.org/tor-package-archive/torbrowser/{v}/tor-expert-bundle-windows-x86_64-{v}.tar.gz",
        "TOR_BUNDLE_ANDROID_ARM64_SHA256": "https://archive.torproject.org/tor-package-archive/torbrowser/{v}/tor-expert-bundle-android-aarch64-{v}.tar.gz",
        "TOR_BUNDLE_ANDROID_ARM_SHA256": "https://archive.torproject.org/tor-package-archive/torbrowser/{v}/tor-expert-bundle-android-armv7-{v}.tar.gz",
        "TOR_BUNDLE_ANDROID_AMD64_SHA256": "https://archive.torproject.org/tor-package-archive/torbrowser/{v}/tor-expert-bundle-android-x86_64-{v}.tar.gz",
    },
    "dnstt": {
        "DNSTT_MODULE_SHA256": "https://proxy.golang.org/www.bamsoftware.com/git/dnstt.git/@v/{v}.zip",
    },
}
VERSION_ENV = {
    "sing-box": "SING_BOX_VERSION", "xray": "XRAY_VERSION",
    "tor": "TOR_EXPERT_BUNDLE_VERSION", "usque": "USQUE_VERSION",
    "byedpi": "BYEDPI_VERSION", "dnstt": "DNSTT_VERSION",
}
# Source-commit pins that must move with a release tag (resolved via API).
COMMIT_ENV = {"usque": "USQUE_SOURCE_COMMIT", "byedpi": "BYEDPI_SOURCE_COMMIT"}


def parse_version(v):
    v = v.strip().lstrip("v")
    pre = bool(re.search(r"-(alpha|beta|rc|pre|dev|nightly)", v, re.I))
    nums = [int(x) for x in re.findall(r"\d+", v.split("-")[0])[:4]]
    return tuple(nums + [0] * (4 - len(nums))), pre


def decide(current, latest, draft=False, prerelease=False):
    """Return (action, reason_fa): update | hold | skip."""
    if draft or prerelease:
        return "skip", "نسخه آزمایشی است و وارد برنامه نمی‌شود"
    cur, _ = parse_version(current)
    new, pre = parse_version(latest)
    if pre:
        return "skip", "نسخه آزمایشی است و وارد برنامه نمی‌شود"
    if new <= cur:
        return "skip", "نسخه تازه‌ای نیست"
    if new[0] != cur[0]:
        return "hold", "جهش نسخه اصلی است و برای بررسی نگه داشته شد"
    return "update", "نسخه پایدار تازه؛ خودکار به‌روز می‌شود"


def fetch(url, token=None):
    req = urllib.request.Request(url, headers={"User-Agent": "mlz-core-update"})
    if token and "api.github.com" in url:
        req.add_header("Authorization", "Bearer " + token)
    with urllib.request.urlopen(req, timeout=120) as r:
        return r.read()


def latest_version(core, token):
    kind, repo = core["source"], core["repo"]
    if kind == "github-release":
        data = json.loads(fetch(f"https://api.github.com/repos/{repo}/releases/latest", token))
        return data["tag_name"], data.get("draft", False), data.get("prerelease", False)
    if kind == "go-module":
        data = json.loads(fetch(f"https://proxy.golang.org/{repo}/@latest"))
        return data["Version"], False, False
    if kind == "tor-expert-bundle":
        html = fetch("https://archive.torproject.org/tor-package-archive/torbrowser/").decode("utf-8", "ignore")
        versions = sorted({m for m in re.findall(r'href="(\d+\.\d+\.\d+)/"', html)},
                          key=lambda v: parse_version(v)[0])
        if not versions:
            raise RuntimeError("tor bundle listing empty")
        return versions[-1], False, False
    raise RuntimeError(f"unsupported source {kind}")


def sha256_of(url):
    return hashlib.sha256(fetch(url)).hexdigest()


def verify_upstream(core_id, version, env, url, digest):
    """Cross-check against upstream-published checksums when they exist."""
    if core_id == "xray":
        dgst = fetch(url + ".dgst").decode("utf-8", "ignore")
        m = re.search(r"SHA2-256=\s*([0-9a-f]{64})", dgst, re.I)
        if not m or m.group(1).lower() != digest:
            raise RuntimeError(f"xray {env}: upstream .dgst mismatch")
    if core_id == "tor":
        sums = fetch(f"https://archive.torproject.org/tor-package-archive/torbrowser/{version}/sha256sums-signed-build.txt").decode("utf-8", "ignore")
        name = url.rsplit("/", 1)[-1]
        m = re.search(r"([0-9a-f]{64})\s+\*?" + re.escape(name), sums)
        if not m or m.group(1) != digest:
            raise RuntimeError(f"tor {env}: upstream sha256sums mismatch")


def patch_env(text, env, value):
    new, n = re.subn(rf"(?m)^(\s*{env}:\s*)'[^']*'", rf"\g<1>'{value}'", text, count=1)
    if n != 1:
        raise RuntimeError(f"env pin {env} not found in release.yml")
    return new


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--apply", action="store_true")
    ap.add_argument("--report", default="")
    args = ap.parse_args()
    token = os.environ.get("GITHUB_TOKEN", "")
    manifest = json.load(open(MANIFEST, encoding="utf-8"))
    release = open(RELEASE_YML, encoding="utf-8").read()
    ci = open(CI_YML, encoding="utf-8").read()
    rows, changed, failed = [], False, False

    for core in manifest["cores"]:
        cid, cur = core["id"], core["version"]
        if not core.get("auto_update"):
            rows.append((core["name"], cur, "—", "نگه‌داری", core.get("hold_reason_fa", "")))
            continue
        try:
            latest, draft, pre = latest_version(core, token)
            action, reason = decide(cur, latest, draft, pre)
            if action != "update":
                rows.append((core["name"], cur, latest, action, reason))
                continue
            if not args.apply:
                rows.append((core["name"], cur, latest, "update", reason + " (بررسی)"))
                changed = True
                continue
            bare = latest.lstrip("v")
            # sing-box/Tor pins are bare versions; others keep the v tag.
            if cid in ("sing-box", "tor"):
                latest = bare
            short = bare[2:] if bare.startswith("0.") else bare
            for env, tpl in ASSETS[cid].items():
                url = tpl.format(v=latest, bare=bare, short=short)
                digest = sha256_of(url)
                verify_upstream(cid, latest, env, url, digest)
                release = patch_env(release, env, digest)
            release = patch_env(release, VERSION_ENV[cid], latest)
            if cid in COMMIT_ENV:
                tag = json.loads(fetch(
                    f"https://api.github.com/repos/{core['repo']}/git/ref/tags/{latest}", token))
                sha = tag["object"]["sha"]
                if tag["object"]["type"] == "tag":
                    sha = json.loads(fetch(tag["object"]["url"], token))["object"]["sha"]
                release = patch_env(release, COMMIT_ENV[cid], sha)
            if cid == "sing-box":
                ci = ci.replace(f"sing-box/releases/download/v{cur}/sing-box-{cur}-",
                                f"sing-box/releases/download/v{bare}/sing-box-{bare}-")
            if cid == "xray":
                ci = ci.replace(f"Xray-core/releases/download/{cur}/",
                                f"Xray-core/releases/download/{latest}/")
            core["version"] = latest
            changed = True
            rows.append((core["name"], cur, latest, "update", reason))
        except Exception as e:  # keep healthy pins, report in Persian
            failed = True
            rows.append((core["name"], cur, "؟", "failed", f"خطا: {e}؛ نسخه سالم قبلی ماند"))

    if args.apply and changed and not failed:
        open(RELEASE_YML, "w", encoding="utf-8").write(release)
        open(CI_YML, "w", encoding="utf-8").write(ci)
        json.dump(manifest, open(MANIFEST, "w", encoding="utf-8"),
                  ensure_ascii=False, indent=2)
    elif args.apply and failed:
        print("::error::core update failed; previous pins kept", file=sys.stderr)

    lines = ["# گزارش آپدیت خودکار هسته‌های MLZ VPN", "",
             "هسته‌ها داخل خود اپ هستند؛ آپدیت با انتشار بعدی برنامه می‌رسد و نصب جدا روی گوشی لازم نیست.", "",
             "| هسته | فعلی | تازه | تصمیم | دلیل |", "|---|---|---|---|---|"]
    for name, cur, latest, action, reason in rows:
        lines.append(f"| {name} | {cur} | {latest} | {action} | {reason} |")
    report = "\n".join(lines) + "\n"
    if args.report:
        open(args.report, "w", encoding="utf-8").write(report)
    print(report)
    print(f"changed={str(changed).lower()} failed={str(failed).lower()}")
    if os.environ.get("GITHUB_OUTPUT"):
        with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as f:
            f.write(f"changed={str(changed).lower()}\nfailed={str(failed).lower()}\n")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
