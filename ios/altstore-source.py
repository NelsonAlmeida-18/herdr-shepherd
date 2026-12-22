#!/usr/bin/env python3
"""Print the AltStore source JSON for one release: altstore-source.py <tag> <ipa> <owner/repo>.

Published as a release asset, so the stable source URL is
https://github.com/<owner/repo>/releases/latest/download/altstore.json
"""
import datetime
import json
import os
import sys

tag, ipa, repo = sys.argv[1:4]
v = tag.lstrip("v")
a, b, c = (int(x) for x in v.split("-")[0].split("."))
raw = f"https://raw.githubusercontent.com/{repo}/main/ios/App/Sources/Assets.xcassets/AppIcon.appiconset/AppIcon.png"

print(json.dumps({
    "name": "Herdr Shepherd",
    "subtitle": "Control your herdr agents from your phone",
    "description": "Releases of the Herdr iOS app. Built unsigned in CI; AltStore signs it with your own Apple ID.",
    "iconURL": raw,
    "website": f"https://github.com/{repo}",
    "tintColor": "#2D6A4F",
    "apps": [{
        "name": "Herdr",
        "bundleIdentifier": "dev.herdrmobile.app",
        "developerName": "Herdr Shepherd",
        "subtitle": "Agent control over Tailscale",
        "localizedDescription": "Monitor and steer the AI agents running in herdr on your computer, over your private Tailscale network.",
        "iconURL": raw,
        "tintColor": "#2D6A4F",
        "category": "developer",
        "screenshots": [],
        "versions": [{
            "version": v,
            "buildVersion": str(a * 10000 + b * 100 + c),  # same scheme as the Android versionCode
            "date": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
            "localizedDescription": f"https://github.com/{repo}/releases/tag/{tag}",
            "downloadURL": f"https://github.com/{repo}/releases/download/{tag}/herdr-shepherd_{tag}.ipa",
            "size": os.path.getsize(ipa),
            "minOSVersion": "17.0",
        }],
        "appPermissions": {"entitlements": [], "privacy": {
            "NSCameraUsageDescription": "Scan the pairing QR code shown on your computer.",
            "NSMicrophoneUsageDescription": "Dictate messages to your agents. Audio is processed on this phone only.",
            "NSSpeechRecognitionUsageDescription": "Turn your voice into text on this phone. Nothing is sent to Apple.",
            "NSFaceIDUsageDescription": "Authorize actions on your agents.",
        }},
    }],
    "news": [],
}, indent=2))
