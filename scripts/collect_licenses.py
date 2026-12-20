"""Collect exact license texts for locked dependencies; no source vendoring."""
import json
import os
from pathlib import Path
import re
import subprocess
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
LICENSES = ROOT / "licenses"
LICENSES.mkdir(exist_ok=True)

UPSTREAM = {
    "NAKAMA-APACHE-2.0.txt": "https://raw.githubusercontent.com/heroiclabs/nakama/master/LICENSE",
    "OPEN-MATCH-APACHE-2.0.txt": "https://raw.githubusercontent.com/googleforgames/open-match/main/LICENSE",
    "GORILLA-WEBSOCKET.txt": "https://raw.githubusercontent.com/gorilla/websocket/main/LICENSE",
    "REDIS-LICENSE.txt": "https://raw.githubusercontent.com/redis/redis/7.4/LICENSE.txt",
}
for name, url in UPSTREAM.items():
    target = LICENSES / name
    if not target.exists():
        with urllib.request.urlopen(url, timeout=40) as response:
            target.write_bytes(response.read())
    if target.stat().st_size < 500:
        raise RuntimeError(f"Incomplete license: {name}")
(ROOT / "LICENSE").write_bytes((LICENSES / "NAKAMA-APACHE-2.0.txt").read_bytes())
go_root = Path(subprocess.check_output(["go", "env", "GOROOT"], cwd=ROOT, text=True).strip())
(LICENSES / "GO-STANDARD-LIBRARY.txt").write_bytes((go_root / "LICENSE").read_bytes())

def copy_notices(source, destination):
    destination.mkdir(parents=True, exist_ok=True)
    copied = 0
    for entry in source.iterdir():
        if entry.is_file() and entry.name.upper().startswith(("LICENSE", "COPYING", "NOTICE")):
            (destination / entry.name).write_bytes(entry.read_bytes())
            copied += 1
    return copied

env = os.environ.copy()
env["GOCACHE"] = str(ROOT / ".runtime" / "go-cache")
raw = subprocess.check_output(["go", "list", "-m", "-json", "all"], cwd=ROOT, env=env, text=True)
decoder = json.JSONDecoder()
module_count = 0
while raw.strip():
    raw = raw.lstrip()
    module, offset = decoder.raw_decode(raw)
    raw = raw[offset:]
    if module.get("Main") or not module.get("Dir"):
        continue
    label = re.sub(r"[^a-zA-Z0-9_.-]", "_", module["Path"] + "@" + module.get("Version", ""))
    module_count += bool(copy_notices(Path(module["Dir"]), LICENSES / "go" / label))

node_modules = ROOT / "web" / "node_modules"
web_count = 0
for package_json in node_modules.glob("*/package.json"):
    source = package_json.parent
    if source.name.startswith("."):
        continue
    package = json.loads(package_json.read_text(encoding="utf-8"))
    name = package.get("name", source.name).replace("/", "_")
    web_count += bool(copy_notices(source, ROOT / "web" / "public" / "licenses" / name))
for package_json in node_modules.glob("@*/*/package.json"):
    source = package_json.parent
    package = json.loads(package_json.read_text(encoding="utf-8"))
    name = package.get("name", source.name).replace("/", "_")
    web_count += bool(copy_notices(source, ROOT / "web" / "public" / "licenses" / name))
print(f"Collected notices for {module_count} Go modules and {web_count} frontend packages.")
