#!/usr/bin/env python3
"""WP1: scan licences of Go modules embedded in the pinned official Hysteria binary.
Read-only against Go module cache; no dependency installation.
"""
import json
import os
import re
import subprocess
import sys

BIN = r"C:\Users\X\AppData\Local\Temp\opencode\h2mp-p4\hysteria-linux-amd64"
CACHE = r"C:\Users\X\go\pkg\mod"


def escape(path):
    return re.sub(r"[A-Z]", lambda m: "!" + m.group(0).lower(), path)


def classify(text):
    t = text.upper()
    if "MOZILLA PUBLIC LICENSE" in t:
        return "MPL-2.0"
    if "GNU AFFERO GENERAL PUBLIC LICENSE" in t:
        return "AGPL"
    if "GNU LESSER GENERAL PUBLIC LICENSE" in t:
        return "LGPL"
    if "GNU GENERAL PUBLIC LICENSE" in t and ("VERSION 3" in t or "VERSION 2" in t or "GENERAL PUBLIC LICENSE" in t):
        return "GPL"
    if "SERVER SIDE PUBLIC LICENSE" in t:
        return "SSPL"
    if "APACHE LICENSE" in t:
        return "Apache-2.0"
    if "MIT LICENSE" in t or "PERMISSION IS HEREBY GRANTED, FREE OF CHARGE" in t:
        return "MIT"
    if "REDISTRIBUTION AND USE IN SOURCE AND BINARY FORMS" in t:
        return "BSD"
    if "ISC" in t or "PERMISSION TO USE, COPY, MODIFY, AND/OR DISTRIBUTE" in t:
        return "ISC"
    if "THE UNLICENSE" in t or "THIS IS FREE AND UNENCUMBERED SOFTWARE" in t:
        return "Unlicense"
    return "OTHER/UNKNOWN"


def main(out):
    proc = subprocess.run(["go", "version", "-m", BIN], capture_output=True, text=True)
    deps = []
    for line in proc.stdout.splitlines():
        parts = line.strip().split("\t")
        if len(parts) >= 3 and parts[0] == "dep":
            deps.append({"path": parts[1], "version": parts[2]})
    rows = []
    for d in deps:
        p, v = d["path"], d["version"]
        # module cache dir uses escaped path and version (replace is already expanded by go version -m)
        cand = os.path.join(CACHE, escape(p) + "@" + escape(v))
        lic = None; lic_text = ""
        if os.path.isdir(cand):
            for name in sorted(os.listdir(cand)):
                if name.upper().startswith("LICENSE") or name.upper() in ("COPYING", "COPYING.TXT", "COPYING.MD", "LICENCE", "LICENCE.MD", "LICENCE.TXT"):
                    fp = os.path.join(cand, name)
                    if os.path.isfile(fp):
                        lic = name
                        lic_text = open(fp, encoding="utf-8", errors="replace").read()
                        break
        cls = classify(lic_text) if lic else "NO_LICENSE_FILE_FOUND"
        if p.startswith("github.com/apernet/hysteria/") and v == "(devel)" and not lic:
            # local replace modules core/extras: LICENSE.md exists in the pinned repository export
            cls = "MIT (local replace module; LICENSE.md in pinned repo)"
        rows.append({"module": p, "version": v, "license_file": lic, "license_class": cls, "cache_dir_present": os.path.isdir(cand)})
    counts = {}
    for r in rows:
        counts[r["license_class"]] = counts.get(r["license_class"], 0) + 1
    result = {"binary": BIN, "go_version_m": proc.stdout.splitlines()[0] if proc.stdout else None,
              "dependency_count": len(rows), "license_counts": counts,
              "non_permissive_or_unknown": [r for r in rows if r["license_class"] in ("GPL", "AGPL", "LGPL", "MPL", "SSPL", "OTHER/UNKNOWN", "NO_LICENSE_FILE_FOUND")],
              "gpl_related": [r for r in rows if r["license_class"] in ("GPL", "AGPL", "LGPL")],
              "all": rows}
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w", encoding="utf-8") as f:
        json.dump(result, f, indent=2)
    print(json.dumps({k: v for k, v in result.items() if k != "all"}, indent=2)[:6000])


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "wp1_binary_licenses.json")
