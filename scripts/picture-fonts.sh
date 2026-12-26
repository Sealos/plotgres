#!/usr/bin/env bash
# Installs the fonts of the pictures that the workflow of the website takes, on its machine.
# Plotgres uses the fonts of the computer, and that machine has none that people see on theirs.
# Many fonts for code draw >= as one sign, which nobody should copy from a picture.
set -euo pipefail

sudo apt-get update --quiet=2
sudo apt-get install --quiet=2 --no-install-recommends fonts-inter fonts-noto-mono
mkdir -p ~/.config/fontconfig
cat >~/.config/fontconfig/fonts.conf <<'END'
<?xml version="1.0"?>
<!DOCTYPE fontconfig SYSTEM "fonts.dtd">
<fontconfig>
  <alias binding="same"><family>system-ui</family><prefer><family>Inter</family></prefer></alias>
  <alias binding="same"><family>sans-serif</family><prefer><family>Inter</family></prefer></alias>
  <alias binding="same"><family>monospace</family><prefer><family>Noto Sans Mono</family></prefer></alias>
</fontconfig>
END
fc-cache
fc-match system-ui
fc-match monospace
