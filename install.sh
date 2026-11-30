#!/usr/bin/env bash
<<<<<<< HEAD
# Build the CLI, symlink it into ~/.local/bin and the skill into ~/.claude/skills.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
mkdir -p ~/.local/bin ~/.claude/skills
(cd "$here" && go build -o bin/claudeban .)
ln -sfn "$here/bin/claudeban" ~/.local/bin/claudeban
ln -sfn "$here/skill/claudeban" ~/.claude/skills/claudeban
"$here/bin/claudeban" init
echo "Installed. Ensure ~/.local/bin is on PATH, then run: claudeban up"
