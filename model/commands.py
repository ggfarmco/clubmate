import json
import re
import sys
from pathlib import Path

root = Path(__file__).resolve().parent
model = {path: path.read_text() for path in root.rglob("*.roots2")}
declared = {}
unwritten = 0


def flat(name):
    return name.replace("_", "").lower()


def said(note, head):
    plain = re.sub(r'"[^"]*"', "", head)
    names = set(re.findall(r"(\w+): ", plain)) | set(re.findall(r"`(\w+)`", note + head))
    if re.search(r"\(\s*(?:workspace: WorkspaceId,\s*)?(?:seen: \w+\??,\s*)?\w+: [A-Z]\w+", plain):
        names.add("id")
    return {flat(name) for name in names}


for text in model.values():
    commands = {}
    note = ""
    for block in re.split(r"\n(?=  [^\s)}])", text):
        if block.startswith("  ["):
            note += block
            continue
        name = re.match(r"  command (\w+)", block)
        head = re.match(r'(?:"[^"]*"|[^"{])*', block).group()
        if name and re.search(r"(^|\s)by [a-z]", re.sub(r'"[^"]*"', "", head)):
            commands[name.group(1)] = said(note, head)
        note = ""
    paths = re.findall(r'^\s*call "([^"]+)"(?: -> (\w+))?', text, re.M)
    named = {action for _, action in paths if action}
    for path, action in paths:
        if action:
            declared[path] = commands.get(action, set())
            continue
        for command in commands.keys() - named:
            declared[path.replace("{command}", command.replace("_", "-"))] = commands[command]
    unwritten += text.count("not written yet")

wanted = {}
for manifest in sorted(root.parent.glob("plugins/*/plugin.json")):
    for command in json.loads(manifest.read_text())["contributes"].get("commands", []):
        wanted[command["id"]] = (command.get("args") or {}).get("properties") or {}

missing = sorted(wanted.keys() - declared.keys())
prefixes = {name.split(".")[0] for name in wanted}
extra = sorted(name for name in declared.keys() - wanted.keys() if name.split(".")[0] in prefixes)
unsaid = sorted(
    f"{name}: {arg}"
    for name in wanted.keys() & declared.keys()
    for arg in wanted[name]
    if arg != "workspace" and flat(arg) not in declared[name]
)
for name in missing:
    print(f"not in the model: {name}")
for name in extra:
    print(f"in no plugin.json: {name}")
for name in unsaid:
    print(f"an argument that the model does not name: {name}")
print(f"{len(wanted) - len(missing)} of {len(wanted)} commands are in the model; {unwritten} places say 'not written yet'")
sys.exit(1 if missing or extra or unsaid else 0)
